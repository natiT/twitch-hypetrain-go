package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/natiT/twitch-hypetrain-go/internal/twitch"
)

const validTestClientID = "abcdefghijklmnopqrstuvwxyz0123"

func clientIDRequest(clientID string) *http.Request {
	request := httptest.NewRequest("POST", "/twitch/client-id", strings.NewReader("clientId="+clientID))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return request
}

// outsideMockMode makes sure a developer's TWITCH_EVENTSUB_MOCK_URL does not
// enable Twitch without a client ID.
func outsideMockMode(t *testing.T) {
	t.Helper()
	t.Setenv("TWITCH_EVENTSUB_MOCK_URL", "")
}

func TestSetClientIDEnablesTwitchAndClearsLogin(t *testing.T) {
	outsideMockMode(t)
	app := newTestApp(t)
	app.config.TwitchAccessToken = "old-token"
	app.config.TwitchLogin = "old_login"

	recorder := httptest.NewRecorder()
	app.handleSetTwitchClientID(recorder, clientIDRequest(validTestClientID))

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	if app.currentTwitch() == nil {
		t.Fatal("no Twitch controller after setting a client ID")
	}
	if app.config.TwitchClientID != validTestClientID {
		t.Errorf("client ID = %q", app.config.TwitchClientID)
	}
	if app.config.TwitchAccessToken != "" || app.config.TwitchLogin != "" {
		t.Errorf("old login kept: token %q login %q", app.config.TwitchAccessToken, app.config.TwitchLogin)
	}
}

func TestTwitchStaysOffUntilClientIDEntered(t *testing.T) {
	outsideMockMode(t)
	app := newTestApp(t)

	if app.currentTwitch() != nil {
		t.Fatal("Twitch enabled without a client ID")
	}
}

func TestSetClientIDRejectsEmptyValue(t *testing.T) {
	outsideMockMode(t)
	app := newTestApp(t)
	app.handleSetTwitchClientID(httptest.NewRecorder(), clientIDRequest(validTestClientID))

	recorder := httptest.NewRecorder()
	app.handleSetTwitchClientID(recorder, clientIDRequest(""))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", recorder.Code)
	}
	if app.config.TwitchClientID != validTestClientID || app.currentTwitch() == nil {
		t.Fatal("an empty submit removed the client ID")
	}
}

func TestSetClientIDRejectsMalformedValue(t *testing.T) {
	outsideMockMode(t)
	app := newTestApp(t)

	for _, clientID := range []string{"short", "UPPERCASE0123456789ABCDEFGHIJK", "abc%26def0123456789012345678"} {
		recorder := httptest.NewRecorder()
		app.handleSetTwitchClientID(recorder, clientIDRequest(clientID))
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("%q: status %d, want 400", clientID, recorder.Code)
		}
	}
	if app.config.TwitchClientID != "" {
		t.Errorf("client ID changed to %q", app.config.TwitchClientID)
	}
}

func TestStaleControllerCannotOverwriteTokens(t *testing.T) {
	outsideMockMode(t)
	app := newTestApp(t)
	staleGeneration := app.twitchGeneration
	app.handleSetTwitchClientID(httptest.NewRecorder(), clientIDRequest(validTestClientID))

	if err := app.persistTwitchTokens(staleGeneration, twitch.TokenSet{AccessToken: "stale"}); err != nil {
		t.Fatal(err)
	}
	app.applyTrainState(staleGeneration, twitch.TrainState{Running: true, CarCount: 3})

	if app.config.TwitchAccessToken != "" {
		t.Errorf("stale controller wrote token %q", app.config.TwitchAccessToken)
	}
	if app.state.Running {
		t.Error("stale controller changed the overlay state")
	}
}
