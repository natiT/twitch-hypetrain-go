package twitch

import (
	"context"
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"time"

	eventsub "github.com/joeyak/go-twitch-eventsub/v3"
)

// Connection states reported through Status.
const (
	StateDisabled        = "disabled"        // no client ID configured
	StateUnauthenticated = "unauthenticated" // no token; streamer must authorize
	StateConnecting      = "connecting"      // authorizing or opening the socket
	StateConnected       = "connected"       // subscribed and listening
	StateError           = "error"           // last attempt failed; will retry
)

const (
	minReconnectDelay  = 2 * time.Second
	maxReconnectDelay  = 60 * time.Second
	tokenRefreshLeeway = 5 * time.Minute
	subscribeTimeout   = 15 * time.Second
	// tokenValidationInterval: Twitch requires apps to validate a user token
	// on startup and hourly while it is in use.
	tokenValidationInterval = time.Hour
)

// Status is a snapshot of the Twitch connection for the setup page.
type Status struct {
	State  string `json:"state"`
	Login  string `json:"login,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// ControllerConfig collects the Controller's dependencies.
type ControllerConfig struct {
	Authenticator      AuthService
	ClientID           string
	ContributorsPerCar int
	LeadSeats          int // riders on the lead car; 0 means ContributorsPerCar
	MaxCars            int
	InitialTokens      TokenSet

	// Persist stores a new (or cleared) token set. Called from background
	// goroutines; must be safe to call concurrently with everything else.
	Persist func(TokenSet) error
	// OnState delivers every overlay state change produced by a hype train
	// event.
	OnState func(TrainState)
}

// Controller owns the Twitch EventSub connection: it keeps a valid user token,
// (re)connects the websocket, subscribes to the hype train events and forwards
// them to the overlay as TrainState updates.
type Controller struct {
	auth     AuthService
	clientID string
	persist  func(TokenSet) error
	onState  func(TrainState)

	mock mockSettings

	sevenTV *SevenTVEmotes

	mu           sync.Mutex
	tokens       TokenSet
	status       Status
	tracker      *TrainTracker
	deviceCancel context.CancelFunc
	lastState    TrainState       // last state sent to onState, re-sent when a passenger's emote changes
	lastEmotes   map[string]Emote // chatter user ID -> last emote they wrote

	restart chan struct{}
}

func NewController(config ControllerConfig) *Controller {
	persist := config.Persist
	if persist == nil {
		persist = func(TokenSet) error { return nil }
	}
	onState := config.OnState
	if onState == nil {
		onState = func(TrainState) {}
	}
	mock := mockSettingsFromEnv()
	initialTokens := config.InitialTokens
	if mock.enabled {
		initialTokens = mock.tokenSet()
		log.Printf("twitch: TWITCH_EVENTSUB_MOCK_URL set; using local mock server %s (broadcaster %s)", mock.websocketURL, mock.userID)
	}

	tracker := NewTrainTracker(config.ContributorsPerCar, config.MaxCars)
	tracker.SetLeadSeats(config.LeadSeats)

	return &Controller{
		auth:       config.Authenticator,
		clientID:   config.ClientID,
		persist:    persist,
		onState:    onState,
		mock:       mock,
		tokens:     initialTokens,
		status:     Status{State: StateUnauthenticated},
		tracker:    tracker,
		sevenTV:    NewSevenTVEmotes(),
		lastEmotes: make(map[string]Emote),
		restart:    make(chan struct{}, 1),
	}
}

// SetLeadSeats changes how many riders the lead car holds, from the next hype
// train event on.
func (controller *Controller) SetLeadSeats(seats int) {
	controller.mu.Lock()
	defer controller.mu.Unlock()
	controller.tracker.SetLeadSeats(seats)
}

// subscriptionURL is the EventSub subscription endpoint to POST to: the local
// mock server when configured, otherwise Twitch.
func (controller *Controller) subscriptionURL() string {
	if controller.mock.enabled {
		return controller.mock.subscriptionURL
	}
	return realSubscriptionURL
}

// subscriptionVersion is the hype train subscription version to request. Twitch
// only serves version 2. The Twitch CLI mock server only implements version 1,
// so mock runs fall back to it; the payload fields this package reads (level,
// total, progress, goal, top_contributions) exist in both versions.
func (controller *Controller) subscriptionVersion() string {
	if controller.mock.enabled {
		return mockHypeTrainSubscriptionVersion
	}
	return hypeTrainSubscriptionVersion
}

// Status returns the current connection snapshot.
func (controller *Controller) Status() Status {
	controller.mu.Lock()
	defer controller.mu.Unlock()
	return controller.status
}

func (controller *Controller) setStatus(status Status) {
	controller.mu.Lock()
	controller.status = status
	controller.mu.Unlock()
}

func (controller *Controller) currentTokens() TokenSet {
	controller.mu.Lock()
	defer controller.mu.Unlock()
	return controller.tokens
}

func (controller *Controller) storeTokens(tokens TokenSet) {
	controller.mu.Lock()
	controller.tokens = tokens
	controller.mu.Unlock()
	if err := controller.persist(tokens); err != nil {
		log.Printf("twitch: could not persist tokens: %v", err)
	}
}

// signalRestart wakes the Run loop so it drops any current connection and
// reconnects with the latest token set.
func (controller *Controller) signalRestart() {
	select {
	case controller.restart <- struct{}{}:
	default:
	}
}

// Run supervises the connection until ctx is cancelled. It reconnects with
// exponential backoff and waits (indefinitely) for authorization when there is
// no token.
func (controller *Controller) Run(ctx context.Context) {
	delay := minReconnectDelay
	for ctx.Err() == nil {
		tokens := controller.currentTokens()
		if tokens.isZero() {
			controller.setStatus(Status{State: StateUnauthenticated, Detail: "authorize Twitch on the setup page"})
			if !controller.waitForRestart(ctx) {
				return
			}
			delay = minReconnectDelay
			continue
		}

		fresh, err := controller.ensureFreshToken(tokens)
		if err != nil {
			controller.setStatus(Status{State: StateError, Detail: err.Error()})
			log.Printf("twitch: %v", err)
			if !controller.sleep(ctx, delay) {
				return
			}
			delay = nextDelay(delay)
			continue
		}

		if controller.runConnection(ctx, fresh) {
			delay = minReconnectDelay
		}
		if ctx.Err() != nil {
			return
		}
		if !controller.sleep(ctx, delay) {
			return
		}
		delay = nextDelay(delay)
	}
}

// ensureFreshToken validates the stored access token and refreshes it when it
// is invalid or close to expiring. The returned token set always carries the
// user identity needed to subscribe.
func (controller *Controller) ensureFreshToken(tokens TokenSet) (TokenSet, error) {
	if controller.mock.enabled {
		return controller.mock.tokenSet(), nil
	}

	needsRefresh := !tokens.Expiry.IsZero() && time.Until(tokens.Expiry) < tokenRefreshLeeway

	if !needsRefresh {
		identity, ok, err := controller.auth.Validate(tokens.AccessToken)
		if err != nil {
			return TokenSet{}, err
		}
		if ok && !hasScope(identity.Scopes, ScopeHypeTrain) {
			return TokenSet{}, errMissingHypeTrainScope
		}
		if ok {
			merged := tokens
			merged.UserID = identity.UserID
			merged.Login = identity.Login
			merged.Expiry = identity.Expiry
			controller.storeTokens(merged)
			return merged, nil
		}
	}

	refreshed, err := controller.auth.Refresh(tokens.RefreshToken)
	if err != nil {
		return TokenSet{}, err
	}
	identity, ok, err := controller.auth.Validate(refreshed.AccessToken)
	if err != nil {
		return TokenSet{}, err
	}
	if !ok {
		return TokenSet{}, errRefreshedTokenInvalid
	}
	if !hasScope(identity.Scopes, ScopeHypeTrain) {
		return TokenSet{}, errMissingHypeTrainScope
	}
	refreshed.UserID = identity.UserID
	refreshed.Login = identity.Login
	refreshed.Expiry = identity.Expiry
	controller.storeTokens(refreshed)
	return refreshed, nil
}

// runConnection opens one websocket session and blocks until it ends. It
// returns true if the session reached the "connected" state, so the caller can
// reset the backoff.
func (controller *Controller) runConnection(ctx context.Context, tokens TokenSet) bool {
	connectionCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var reachedConnected atomic.Bool
	var startSevenTV sync.Once // OnWelcome fires again after a Twitch-initiated reconnect

	watchdogDone := make(chan struct{})
	go func() {
		select {
		case <-controller.restart:
			cancel()
		case <-watchdogDone:
		}
	}()
	defer close(watchdogDone)

	client := eventsub.NewClient()
	if controller.mock.enabled {
		client = eventsub.NewClientWithUrl(controller.mock.websocketURL)
	}
	client.OnError(func(err error) { log.Printf("twitch: eventsub: %v", err) })
	client.OnRevoke(func(message eventsub.RevokeMessage) {
		controller.setStatus(Status{State: StateError, Login: tokens.Login, Detail: "Twitch revoked the hype train subscription"})
		cancel()
	})
	client.OnRawEvent(func(rawPayload string, _ eventsub.MessageMetadata, subscription eventsub.PayloadSubscription) {
		controller.handleRawEvent(subscription.Type, rawPayload)
	})
	client.OnWelcome(func(message eventsub.WelcomeMessage) {
		if err := controller.subscribeAll(connectionCtx, message.Payload.Session.ID, tokens); err != nil {
			controller.setStatus(Status{State: StateError, Login: tokens.Login, Detail: err.Error()})
			log.Printf("twitch: %v", err)
			cancel()
			return
		}
		reachedConnected.Store(true)
		detail := "listening for hype train events and chat emotes"
		if chatErr := controller.subscribeChat(connectionCtx, message.Payload.Session.ID, tokens); chatErr != nil {
			log.Printf("twitch: chat emotes disabled: %v", chatErr)
			detail = chatOffDetail(chatErr)
		}
		controller.setStatus(Status{State: StateConnected, Login: tokens.Login, Detail: detail})
		startSevenTV.Do(func() {
			go controller.sevenTV.KeepFresh(connectionCtx, tokens.UserID)
			go controller.keepTokenValid(connectionCtx, cancel)
		})
	})

	controller.setStatus(Status{State: StateConnecting, Login: tokens.Login, Detail: "connecting to Twitch EventSub"})
	if err := client.ConnectWithContext(connectionCtx); err != nil && ctx.Err() == nil {
		log.Printf("twitch: eventsub connection ended: %v", err)
	}
	return reachedConnected.Load()
}

// keepTokenValid re-validates (and if needed refreshes) the token every
// tokenValidationInterval while the connection is up. When that fails the
// connection is dropped; Run then retries with backoff and reports the error.
func (controller *Controller) keepTokenValid(ctx context.Context, dropConnection context.CancelFunc) {
	ticker := time.NewTicker(tokenValidationInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if _, err := controller.ensureFreshToken(controller.currentTokens()); err != nil {
			log.Printf("twitch: hourly token check failed: %v", err)
			controller.setStatus(Status{State: StateError, Detail: err.Error()})
			dropConnection()
			return
		}
	}
}

// subscribeAll creates all three hype train subscriptions for the session.
func (controller *Controller) subscribeAll(ctx context.Context, sessionID string, tokens TokenSet) error {
	if tokens.UserID == "" {
		return errMissingUserID
	}
	subscribeCtx, cancel := context.WithTimeout(ctx, subscribeTimeout)
	defer cancel()

	for subscriptionType := range hypeTrainSubscriptions {
		_, err := eventsub.SubscribeEventUrlWithContext(subscribeCtx, eventsub.SubscribeRequest{
			SessionID:       sessionID,
			ClientID:        controller.clientID,
			AccessToken:     tokens.AccessToken,
			VersionOverride: controller.subscriptionVersion(),
			Event:           subscriptionType,
			Condition:       map[string]string{"broadcaster_user_id": tokens.UserID},
		}, controller.subscriptionURL())
		if err != nil {
			return errSubscribe{subscriptionType: string(subscriptionType), cause: err}
		}
	}
	return nil
}

func chatOffDetail(chatErr error) string {
	if errors.Is(chatErr, errChatNotInMock) {
		return "listening for hype train events; chat emotes off in mock mode"
	}
	return "listening for hype train events; chat emotes off (log out and authorize Twitch again)"
}

// subscribeChat subscribes to the channel's chat so passengers' emotes can be
// shown. It fails for a token authorized before the chat scope was added;
// the caller treats that as "emotes off", not as a broken connection. The
// Twitch CLI mock server has no chat events, so mock runs skip it.
func (controller *Controller) subscribeChat(ctx context.Context, sessionID string, tokens TokenSet) error {
	if controller.mock.enabled {
		return errChatNotInMock
	}
	subscribeCtx, cancel := context.WithTimeout(ctx, subscribeTimeout)
	defer cancel()
	_, err := eventsub.SubscribeEventUrlWithContext(subscribeCtx, eventsub.SubscribeRequest{
		SessionID:       sessionID,
		ClientID:        controller.clientID,
		AccessToken:     tokens.AccessToken,
		VersionOverride: chatSubscriptionVer,
		Event:           eventsub.SubChannelChatMessage,
		Condition:       map[string]string{"broadcaster_user_id": tokens.UserID, "user_id": tokens.UserID},
	}, controller.subscriptionURL())
	if err != nil {
		return errSubscribe{subscriptionType: string(eventsub.SubChannelChatMessage), cause: err}
	}
	return nil
}

func (controller *Controller) handleRawEvent(subscriptionType eventsub.EventSubscription, rawPayload string) {
	if subscriptionType == eventsub.SubChannelChatMessage {
		controller.handleChatMessage([]byte(rawPayload))
		return
	}
	if _, isHypeTrain := hypeTrainSubscriptions[subscriptionType]; !isHypeTrain {
		return
	}
	event, err := parseHypeEvent(subscriptionType, []byte(rawPayload))
	if err != nil {
		log.Printf("twitch: %v", err)
		return
	}

	controller.mu.Lock()
	state := controller.withEmotesLocked(controller.tracker.Apply(event))
	controller.lastState = state
	controller.mu.Unlock()

	controller.onState(state)
}

// sleep waits for delay, a restart signal, or ctx cancellation. It returns
// false only when ctx was cancelled.
func (controller *Controller) sleep(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-controller.restart:
		return true
	case <-timer.C:
		return true
	}
}

// waitForRestart blocks until a restart signal or ctx cancellation. It returns
// false only when ctx was cancelled.
func (controller *Controller) waitForRestart(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-controller.restart:
		return true
	}
}

func hasScope(scopes []string, wanted string) bool {
	for _, scope := range scopes {
		if scope == wanted {
			return true
		}
	}
	return false
}

func nextDelay(current time.Duration) time.Duration {
	doubled := current * 2
	if doubled > maxReconnectDelay {
		return maxReconnectDelay
	}
	return doubled
}
