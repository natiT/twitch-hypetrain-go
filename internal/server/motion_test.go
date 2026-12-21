package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func idleMotionRequest(enabled string) *http.Request {
	request := httptest.NewRequest("POST", "/idle-motion", strings.NewReader("enabled="+enabled))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return request
}

func TestSetIdleMotionUpdatesConfigAndState(t *testing.T) {
	app := newTestApp(t)

	recorder := httptest.NewRecorder()
	app.handleSetIdleMotion(recorder, idleMotionRequest("true"))

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	if !app.config.IdleMotion || !app.state.IdleMotion {
		t.Fatalf("config %v / state %v, want both true", app.config.IdleMotion, app.state.IdleMotion)
	}
}

func TestSetIdleMotionRejectsGarbage(t *testing.T) {
	app := newTestApp(t)

	recorder := httptest.NewRecorder()
	app.handleSetIdleMotion(recorder, idleMotionRequest("maybe"))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", recorder.Code)
	}
}
