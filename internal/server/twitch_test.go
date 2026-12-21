package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/natiT/twitch-hypetrain-go/internal/twitch"
)

func TestTwitchAuthStatusReportsDisabledWithoutClientID(t *testing.T) {
	app := newTestApp(t)
	if app.twitch != nil {
		t.Fatal("expected no Twitch controller without a client ID")
	}

	recorder := httptest.NewRecorder()
	app.handleTwitchAuthStatus(recorder, httptest.NewRequest("GET", "/twitch/auth/status", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d", recorder.Code)
	}
	var status twitch.Status
	if err := json.Unmarshal(recorder.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if status.State != twitch.StateDisabled {
		t.Fatalf("state = %q, want %q", status.State, twitch.StateDisabled)
	}
}

func TestTwitchAuthStartUnavailableWithoutClientID(t *testing.T) {
	app := newTestApp(t)
	recorder := httptest.NewRecorder()
	app.handleTwitchAuthStart(recorder, httptest.NewRequest("POST", "/twitch/auth/start", nil))

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", recorder.Code)
	}
}

func TestApplyTrainStateUpdatesOverlayAndBroadcasts(t *testing.T) {
	app := newTestApp(t)

	messages := make(chan string, 1)
	app.mutex.Lock()
	app.clients[messages] = struct{}{}
	app.mutex.Unlock()

	app.applyTrainState(app.twitchGeneration, twitch.TrainState{
		Running:     true,
		CarCount:    4,
		StarterName: "Ann",
		CarPassengers: [][]twitch.Passenger{
			{{UserID: "a", Name: "Ann", Emote: &twitch.Emote{Name: "Kappa", URL: "https://example.test/kappa"}}, {UserID: "b", Name: "Bob"}},
			{{UserID: "c", Name: "Cid"}},
		},
	})

	app.mutex.Lock()
	gotRunning, gotCars := app.state.Running, app.state.CarCount
	gotLead, gotBodies := app.state.LeadPassengers, app.state.BodyPassengers
	app.mutex.Unlock()
	if !gotRunning || gotCars != 4 {
		t.Fatalf("state = running:%v cars:%d, want running:true cars:4", gotRunning, gotCars)
	}
	if len(gotLead) != 2 || gotLead[0].Name != "Ann" || gotLead[0].EmoteURL != "https://example.test/kappa" || len(gotBodies) != 1 || gotBodies[0][0].Name != "Cid" {
		t.Fatalf("passengers = lead:%v bodies:%v, want lead:[Ann Bob] bodies:[[Cid]]", gotLead, gotBodies)
	}

	select {
	case message := <-messages:
		if !strings.Contains(message, `"carCount":4`) || !strings.Contains(message, `"running":true`) || !strings.Contains(message, `"leadPassengers":[{"name":"Ann","emoteUrl":"https://example.test/kappa"},{"name":"Bob","emoteUrl":""}]`) {
			t.Fatalf("broadcast payload: %s", message)
		}
	default:
		t.Fatal("expected a broadcast message")
	}
}

func TestApplyTrainStateClampsCarCount(t *testing.T) {
	app := newTestApp(t)
	app.applyTrainState(app.twitchGeneration, twitch.TrainState{Running: true, CarCount: maxBodyCars + 25})

	app.mutex.Lock()
	defer app.mutex.Unlock()
	if app.state.CarCount != maxBodyCars {
		t.Fatalf("CarCount = %d, want clamped to %d", app.state.CarCount, maxBodyCars)
	}
}
