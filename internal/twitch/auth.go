package twitch

import (
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	helix "github.com/nicklaw5/helix/v2"
)

// ScopeHypeTrain lets EventSub deliver channel.hype_train.* notifications for
// the authorizing user's own channel. Without it the overlay cannot work.
const ScopeHypeTrain = "channel:read:hype_train"

// TokenSet is a user access token plus the identity it belongs to. A zero
// TokenSet (empty AccessToken) means "not authorized".
type TokenSet struct {
	AccessToken  string
	RefreshToken string
	UserID       string
	Login        string
	Expiry       time.Time
	Scopes       []string // filled by Validate only; not persisted
}

func (token TokenSet) isZero() bool {
	return token.AccessToken == ""
}

// DevicePrompt is what the setup page shows the streamer to complete the Device
// Code Flow: a short code to type at a Twitch URL.
type DevicePrompt struct {
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresInSec    int    `json:"expires_in"`
	IntervalSec     int    `json:"interval"`
}

// Authenticator wraps the helix OAuth endpoints used by the Device Code Flow
// and by token refresh/validation. helix mutates its client on ValidateToken,
// and the Run loop, the device-code poller and Logout call in from different
// goroutines, so every call holds mutex.
type Authenticator struct {
	mutex      sync.Mutex
	client     *helix.Client
	clientID   string
	scopes     []string
	httpClient *http.Client // device code flow; see devicecode.go
}

// AuthService is what the Controller needs from Twitch's OAuth endpoints.
// *Authenticator implements it; tests substitute a fake.
type AuthService interface {
	RequestDevicePrompt() (prompt DevicePrompt, deviceCode string, err error)
	PollDeviceToken(deviceCode string) (TokenSet, PollOutcome, error)
	Refresh(refreshToken string) (TokenSet, error)
	Validate(accessToken string) (identity TokenSet, ok bool, err error)
	Revoke(accessToken string)
}

// twitchRequestTimeout bounds every call to Twitch's OAuth endpoints. helix
// would otherwise use http.DefaultClient, which never times out: a hung
// connection would block Validate/Refresh/Revoke (and Logout) forever while
// holding the Authenticator's mutex.
const twitchRequestTimeout = 15 * time.Second

// NewAuthenticator creates the OAuth client for one Twitch application.
func NewAuthenticator(clientID string) (*Authenticator, error) {
	httpClient := &http.Client{Timeout: twitchRequestTimeout}
	client, err := helix.NewClient(&helix.Options{ClientID: clientID, HTTPClient: httpClient})
	if err != nil {
		return nil, fmt.Errorf("creating Twitch API client: %w", err)
	}
	return &Authenticator{
		client:     client,
		clientID:   clientID,
		scopes:     []string{ScopeHypeTrain, ScopeUserReadChat},
		httpClient: httpClient,
	}, nil
}

// Refresh exchanges a refresh token for a fresh access token.
func (auth *Authenticator) Refresh(refreshToken string) (TokenSet, error) {
	if refreshToken == "" {
		return TokenSet{}, fmt.Errorf("no refresh token stored")
	}
	auth.mutex.Lock()
	response, err := auth.client.RefreshUserAccessToken(refreshToken)
	auth.mutex.Unlock()
	if err != nil {
		return TokenSet{}, fmt.Errorf("refreshing token: %w", err)
	}
	if response.StatusCode/100 != 2 || response.Data.AccessToken == "" {
		return TokenSet{}, fmt.Errorf("refreshing token: %s", describeError(response.ResponseCommon))
	}
	return TokenSet{
		AccessToken:  response.Data.AccessToken,
		RefreshToken: response.Data.RefreshToken,
		Expiry:       expiryFromNow(response.Data.ExpiresIn),
	}, nil
}

// Validate checks an access token and fills in the identity and real expiry it
// carries. ok is false for an expired or revoked token (with no error).
func (auth *Authenticator) Validate(accessToken string) (identity TokenSet, ok bool, err error) {
	if accessToken == "" {
		return TokenSet{}, false, nil
	}
	auth.mutex.Lock()
	valid, response, err := auth.client.ValidateToken(accessToken)
	auth.mutex.Unlock()
	if err != nil {
		return TokenSet{}, false, fmt.Errorf("validating token: %w", err)
	}
	if !valid {
		return TokenSet{}, false, nil
	}
	return TokenSet{
		AccessToken: accessToken,
		UserID:      response.Data.UserID,
		Login:       response.Data.Login,
		Expiry:      expiryFromNow(response.Data.ExpiresIn),
		Scopes:      response.Data.Scopes,
	}, true, nil
}

// Revoke best-effort invalidates an access token on logout. A failure is only
// logged: the token is forgotten locally either way and expires on its own.
func (auth *Authenticator) Revoke(accessToken string) {
	if accessToken == "" {
		return
	}
	auth.mutex.Lock()
	response, err := auth.client.RevokeUserAccessToken(accessToken)
	auth.mutex.Unlock()
	if err != nil {
		log.Printf("twitch: revoking token: %v", err)
		return
	}
	if response.StatusCode/100 != 2 {
		log.Printf("twitch: revoking token: %s", describeError(response.ResponseCommon))
	}
}

func expiryFromNow(expiresInSeconds int) time.Time {
	if expiresInSeconds <= 0 {
		return time.Time{}
	}
	return time.Now().Add(time.Duration(expiresInSeconds) * time.Second)
}

func describeError(response helix.ResponseCommon) string {
	for _, candidate := range []string{response.ErrorMessage, response.Error} {
		if candidate != "" {
			return candidate
		}
	}
	if response.StatusCode != 0 {
		return fmt.Sprintf("HTTP %d", response.StatusCode)
	}
	return "unknown error"
}
