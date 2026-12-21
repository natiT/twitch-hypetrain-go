package twitch

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// outsideMockMode makes sure a developer's TWITCH_EVENTSUB_MOCK_URL does not
// switch the controller under test to the CLI mock.
func outsideMockMode(t *testing.T) {
	t.Helper()
	t.Setenv("TWITCH_EVENTSUB_MOCK_URL", "")
}

func TestEnsureFreshToken(t *testing.T) {
	outsideMockMode(t)
	soon := time.Now().Add(time.Minute)

	tests := []struct {
		name            string
		stored          TokenSet
		setup           func(auth *fakeAuth)
		wantErr         error // nil = success
		wantAccessToken string
		wantRefresh     bool
	}{
		{
			name:            "valid token with the hype train scope",
			stored:          TokenSet{AccessToken: "good", RefreshToken: "r"},
			setup:           func(auth *fakeAuth) { auth.validWithScopes("good", ScopeHypeTrain, ScopeUserReadChat) },
			wantAccessToken: "good",
		},
		{
			name:    "valid token without the hype train scope",
			stored:  TokenSet{AccessToken: "scopeless", RefreshToken: "r"},
			setup:   func(auth *fakeAuth) { auth.validWithScopes("scopeless") },
			wantErr: errMissingHypeTrainScope,
		},
		{
			name:   "expired token is refreshed",
			stored: TokenSet{AccessToken: "expired", RefreshToken: "r"},
			setup: func(auth *fakeAuth) {
				auth.refreshed = TokenSet{AccessToken: "fresh", RefreshToken: "r2"}
				auth.validWithScopes("fresh", ScopeHypeTrain)
			},
			wantAccessToken: "fresh",
			wantRefresh:     true,
		},
		{
			name:   "token about to expire is refreshed without validating it first",
			stored: TokenSet{AccessToken: "old", RefreshToken: "r", Expiry: soon},
			setup: func(auth *fakeAuth) {
				auth.validWithScopes("old", ScopeHypeTrain)
				auth.refreshed = TokenSet{AccessToken: "fresh", RefreshToken: "r2"}
				auth.validWithScopes("fresh", ScopeHypeTrain)
			},
			wantAccessToken: "fresh",
			wantRefresh:     true,
		},
		{
			name:   "refresh rejected by Twitch",
			stored: TokenSet{AccessToken: "expired", RefreshToken: "revoked"},
			setup: func(auth *fakeAuth) {
				auth.refreshErr = errors.New("invalid refresh token")
			},
			wantErr:     errAnyFailure,
			wantRefresh: true,
		},
		{
			name:   "refreshed token does not validate",
			stored: TokenSet{AccessToken: "expired", RefreshToken: "r"},
			setup: func(auth *fakeAuth) {
				auth.refreshed = TokenSet{AccessToken: "broken"}
			},
			wantErr:     errRefreshedTokenInvalid,
			wantRefresh: true,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			auth := newFakeAuth()
			testCase.setup(auth)
			recorder := &persistRecorder{}
			controller := newTestController(auth, testCase.stored, recorder)

			got, err := controller.ensureFreshToken(testCase.stored)

			_, refreshes := auth.counts()
			if (refreshes > 0) != testCase.wantRefresh {
				t.Errorf("refresh calls = %d, want refresh %v", refreshes, testCase.wantRefresh)
			}
			if testCase.wantErr != nil {
				if err == nil {
					t.Fatalf("got %+v, want an error", got)
				}
				if testCase.wantErr != errAnyFailure && !errors.Is(err, testCase.wantErr) {
					t.Fatalf("err = %v, want %v", err, testCase.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.AccessToken != testCase.wantAccessToken || got.UserID != "42" {
				t.Errorf("token = %+v, want %q for user 42", got, testCase.wantAccessToken)
			}
			persisted, saved := recorder.last()
			if !saved || persisted.AccessToken != testCase.wantAccessToken {
				t.Errorf("persisted %+v, want %q", persisted, testCase.wantAccessToken)
			}
		})
	}
}

// errAnyFailure marks table cases that expect an error of any kind.
var errAnyFailure = errors.New("any error")

func TestRunWaitsForAuthorizationWithoutToken(t *testing.T) {
	outsideMockMode(t)
	synctest.Test(t, func(t *testing.T) {
		auth := newFakeAuth()
		controller := newTestController(auth, TokenSet{}, &persistRecorder{})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})

		go func() {
			controller.Run(ctx)
			close(done)
		}()
		synctest.Wait()

		if state := controller.Status().State; state != StateUnauthenticated {
			t.Fatalf("state = %q, want %q", state, StateUnauthenticated)
		}
		if validates, _ := auth.counts(); validates != 0 {
			t.Errorf("validated %d times without a token", validates)
		}

		cancel()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("Run did not return after cancel")
		}
	})
}

func TestRunRetriesFailedValidationWithBackoff(t *testing.T) {
	outsideMockMode(t)
	synctest.Test(t, func(t *testing.T) {
		auth := newFakeAuth()
		auth.validations["tok"] = validation{err: errors.New("network unreachable")}
		controller := newTestController(auth, TokenSet{AccessToken: "tok", RefreshToken: "r"}, &persistRecorder{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go controller.Run(ctx)
		synctest.Wait()

		if state := controller.Status().State; state != StateError {
			t.Fatalf("state = %q, want %q", state, StateError)
		}
		assertValidateCalls(t, auth, 1)

		time.Sleep(minReconnectDelay) // first backoff step
		synctest.Wait()
		assertValidateCalls(t, auth, 2)

		time.Sleep(minReconnectDelay) // the second step is twice as long
		synctest.Wait()
		assertValidateCalls(t, auth, 2)

		time.Sleep(minReconnectDelay)
		synctest.Wait()
		assertValidateCalls(t, auth, 3)
	})
}

func assertValidateCalls(t *testing.T, auth *fakeAuth, want int) {
	t.Helper()
	if validates, _ := auth.counts(); validates != want {
		t.Fatalf("validate calls = %d, want %d", validates, want)
	}
}

func TestKeepTokenValidChecksHourlyAndDropsConnectionOnFailure(t *testing.T) {
	outsideMockMode(t)
	synctest.Test(t, func(t *testing.T) {
		auth := newFakeAuth()
		auth.validWithScopes("tok", ScopeHypeTrain)
		controller := newTestController(auth, TokenSet{AccessToken: "tok", RefreshToken: "r"}, &persistRecorder{})
		connectionCtx, dropConnection := context.WithCancel(context.Background())
		defer dropConnection()

		go controller.keepTokenValid(connectionCtx, dropConnection)

		time.Sleep(tokenValidationInterval - time.Second)
		synctest.Wait()
		assertValidateCalls(t, auth, 0)

		time.Sleep(time.Second)
		synctest.Wait()
		assertValidateCalls(t, auth, 1)
		if connectionCtx.Err() != nil {
			t.Fatal("connection dropped although the token is valid")
		}

		// Twitch revokes the token and the refresh fails before the next check.
		auth.mutex.Lock()
		auth.validations["tok"] = validation{ok: false}
		auth.refreshErr = errors.New("invalid refresh token")
		auth.mutex.Unlock()

		time.Sleep(tokenValidationInterval)
		synctest.Wait()

		if connectionCtx.Err() == nil {
			t.Fatal("connection kept open with an invalid token")
		}
		if state := controller.Status().State; state != StateError {
			t.Errorf("state = %q, want %q", state, StateError)
		}
	})
}

func TestNextDelay(t *testing.T) {
	tests := []struct {
		name    string
		current time.Duration
		want    time.Duration
	}{
		{name: "doubles", current: minReconnectDelay, want: 2 * minReconnectDelay},
		{name: "caps at the maximum", current: maxReconnectDelay - time.Second, want: maxReconnectDelay},
		{name: "stays at the maximum", current: maxReconnectDelay, want: maxReconnectDelay},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			if got := nextDelay(testCase.current); got != testCase.want {
				t.Errorf("nextDelay(%v) = %v, want %v", testCase.current, got, testCase.want)
			}
		})
	}
}
