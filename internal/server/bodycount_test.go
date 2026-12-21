package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
)

func bodyCountRequest(count string) *http.Request {
	request := httptest.NewRequest("POST", "/body-count", strings.NewReader("count="+count))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return request
}

func TestSetBodyCountLimitsOverlayBodies(t *testing.T) {
	app := newTestApp(t)
	if len(app.state.Bodies) != config.DefaultBodyCount {
		t.Fatalf("default bodies = %d, want %d", len(app.state.Bodies), config.DefaultBodyCount)
	}

	recorder := httptest.NewRecorder()
	app.handleSetBodyCount(recorder, bodyCountRequest("2"))

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	if app.config.BodyCount != 2 || len(app.state.Bodies) != 2 {
		t.Fatalf("count = %d, bodies = %d, want 2/2", app.config.BodyCount, len(app.state.Bodies))
	}
}

func TestSetBodyCountRejectsOutOfRange(t *testing.T) {
	app := newTestApp(t)
	for _, count := range []string{"0", "11", "many"} {
		recorder := httptest.NewRecorder()
		app.handleSetBodyCount(recorder, bodyCountRequest(count))
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("count %q: status %d, want 400", count, recorder.Code)
		}
	}
	if app.config.BodyCount != config.DefaultBodyCount {
		t.Errorf("count changed to %d", app.config.BodyCount)
	}
}
