package twitch

import (
	"sync"
	"time"
)

// validation is the fake's answer for one access token.
type validation struct {
	identity TokenSet
	ok       bool
	err      error
}

// pollStep is the fake's answer to one PollDeviceToken call.
type pollStep struct {
	token   TokenSet
	outcome PollOutcome
	err     error
}

// fakeAuth stands in for Twitch's OAuth endpoints. Safe for concurrent use,
// because the Controller calls it from its own goroutines.
type fakeAuth struct {
	mutex sync.Mutex

	prompt      DevicePrompt
	validations map[string]validation // access token -> answer
	refreshed   TokenSet
	refreshErr  error
	pollSteps   []pollStep

	validateCalls int
	refreshCalls  int
	pollTimes     []time.Time
	revoked       []string
}

func newFakeAuth() *fakeAuth {
	return &fakeAuth{validations: make(map[string]validation)}
}

// validWithScopes registers accessToken as valid for user "42" with scopes.
func (auth *fakeAuth) validWithScopes(accessToken string, scopes ...string) {
	auth.mutex.Lock()
	defer auth.mutex.Unlock()
	auth.validations[accessToken] = validation{
		identity: TokenSet{AccessToken: accessToken, UserID: "42", Login: "streamer", Scopes: scopes},
		ok:       true,
	}
}

func (auth *fakeAuth) RequestDevicePrompt() (DevicePrompt, string, error) {
	return auth.prompt, "device-code", nil
}

func (auth *fakeAuth) PollDeviceToken(string) (TokenSet, PollOutcome, error) {
	auth.mutex.Lock()
	defer auth.mutex.Unlock()
	auth.pollTimes = append(auth.pollTimes, time.Now())
	if len(auth.pollSteps) == 0 {
		return TokenSet{}, PollPending, nil
	}
	step := auth.pollSteps[0]
	auth.pollSteps = auth.pollSteps[1:]
	return step.token, step.outcome, step.err
}

func (auth *fakeAuth) Refresh(string) (TokenSet, error) {
	auth.mutex.Lock()
	defer auth.mutex.Unlock()
	auth.refreshCalls++
	return auth.refreshed, auth.refreshErr
}

func (auth *fakeAuth) Validate(accessToken string) (TokenSet, bool, error) {
	auth.mutex.Lock()
	defer auth.mutex.Unlock()
	auth.validateCalls++
	answer := auth.validations[accessToken]
	return answer.identity, answer.ok, answer.err
}

func (auth *fakeAuth) Revoke(accessToken string) {
	auth.mutex.Lock()
	defer auth.mutex.Unlock()
	auth.revoked = append(auth.revoked, accessToken)
}

func (auth *fakeAuth) counts() (validates int, refreshes int) {
	auth.mutex.Lock()
	defer auth.mutex.Unlock()
	return auth.validateCalls, auth.refreshCalls
}

// persistRecorder collects every token set the Controller persists.
type persistRecorder struct {
	mutex sync.Mutex
	saved []TokenSet
}

func (recorder *persistRecorder) persist(tokens TokenSet) error {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	recorder.saved = append(recorder.saved, tokens)
	return nil
}

func (recorder *persistRecorder) last() (TokenSet, bool) {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	if len(recorder.saved) == 0 {
		return TokenSet{}, false
	}
	return recorder.saved[len(recorder.saved)-1], true
}

// newTestController wires a Controller to fakes, outside mock mode.
func newTestController(auth *fakeAuth, initial TokenSet, recorder *persistRecorder) *Controller {
	return NewController(ControllerConfig{
		Authenticator:      auth,
		ClientID:           "test-client",
		ContributorsPerCar: 2,
		MaxCars:            60,
		InitialTokens:      initial,
		Persist:            recorder.persist,
	})
}
