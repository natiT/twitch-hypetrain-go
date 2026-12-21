package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
)

func nameLayoutRequest(slot string, body string) *http.Request {
	request := httptest.NewRequest("POST", "/name-layout/"+slot, strings.NewReader(body))
	request.SetPathValue("slot", slot)
	request.Header.Set("Content-Type", "application/json")
	return request
}

func TestSetNameLayoutStoresClampedSeats(t *testing.T) {
	app := newTestApp(t)
	recorder := httptest.NewRecorder()

	app.handleSetNameLayout(recorder, nameLayoutRequest("body2",
		`{"fontSize":999,"seats":[{"x":30,"y":20},{"x":500,"y":-500}]}`))

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	stored := app.config.BodySlots[1].Names
	if stored.FontSizePx != config.NameFontSizeMax {
		t.Errorf("font size = %d, want clamped to %d", stored.FontSizePx, config.NameFontSizeMax)
	}
	if stored.Seats[0] != (config.SeatPosition{XPercent: 30, YPercent: 20}) {
		t.Errorf("seat 1 = %+v, want {30 20}", stored.Seats[0])
	}
	if stored.Seats[1] != (config.SeatPosition{XPercent: config.NameXPercentMax, YPercent: config.NameYPercentMin}) {
		t.Errorf("seat 2 = %+v, want clamped", stored.Seats[1])
	}
	if app.state.Bodies[1].Names.Seats[0].X != 30 {
		t.Errorf("overlay state not refreshed: %+v", app.state.Bodies[1].Names)
	}
}

func TestSetNameLayoutPadsMissingSeats(t *testing.T) {
	app := newTestApp(t)

	app.handleSetNameLayout(httptest.NewRecorder(), nameLayoutRequest("lead", `{"fontSize":20,"seats":[]}`))

	if len(app.config.LeadNames.Seats) != config.DefaultContributorsPerCar {
		t.Fatalf("seats = %d, want %d", len(app.config.LeadNames.Seats), config.DefaultContributorsPerCar)
	}
}

func TestSetNameLayoutRejectsUnknownSlotAndBadJSON(t *testing.T) {
	app := newTestApp(t)

	unknown := httptest.NewRecorder()
	app.handleSetNameLayout(unknown, nameLayoutRequest("roof", `{"fontSize":20}`))
	if unknown.Code != http.StatusBadRequest {
		t.Errorf("unknown slot: status %d, want 400", unknown.Code)
	}

	malformed := httptest.NewRecorder()
	app.handleSetNameLayout(malformed, nameLayoutRequest("lead", `{not json`))
	if malformed.Code != http.StatusBadRequest {
		t.Errorf("bad JSON: status %d, want 400", malformed.Code)
	}
}

func TestDebugStartFillsSampleNames(t *testing.T) {
	app := newTestApp(t)
	request := httptest.NewRequest("POST", "/trigger/start", nil)
	request.SetPathValue("action", "start")

	app.handleTrigger(httptest.NewRecorder(), request)

	if len(app.state.LeadPassengers) != config.DefaultContributorsPerCar || app.state.LeadPassengers[0].Name != "User 1" {
		t.Fatalf("lead passengers = %v", app.state.LeadPassengers)
	}
}
