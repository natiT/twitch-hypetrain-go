package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
)

const testLocalHost = "localhost:7171"

func newTestRouter(t *testing.T) http.Handler {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	dir := t.TempDir()
	return NewRouter(ctx, config.Default(), filepath.Join(dir, "config.json"), filepath.Join(dir, "data"))
}

// localRequest builds a request the way OBS or the setup page sends it:
// addressed to localhost.
func localRequest(method string, path string) *http.Request {
	request := httptest.NewRequest(method, path, nil)
	request.Host = testLocalHost
	return request
}

func TestRouterServesEmbeddedPages(t *testing.T) {
	router := newTestRouter(t)

	tests := []struct {
		name       string
		path       string
		wantStatus int
	}{
		{name: "setup page", path: "/setup/setup.html", wantStatus: http.StatusOK},
		{name: "name editor script", path: "/setup/name-editor.js", wantStatus: http.StatusOK},
		{name: "setup guide image", path: "/setup/img/twitch-step1-login.png", wantStatus: http.StatusOK},
		{name: "missing setup image", path: "/setup/img/nope.png", wantStatus: http.StatusNotFound},
		{name: "overlay page", path: "/overlay/overlay.html", wantStatus: http.StatusOK},
		{name: "overlay stylesheet", path: "/overlay/overlay.css", wantStatus: http.StatusOK},
		{name: "embed source is not served", path: "/setup/embed.go", wantStatus: http.StatusNotFound},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, localRequest(http.MethodGet, testCase.path))
			if recorder.Code != testCase.wantStatus {
				t.Errorf("status %d, want %d", recorder.Code, testCase.wantStatus)
			}
		})
	}
}

func TestRouterRejectsCrossSiteTrigger(t *testing.T) {
	router := newTestRouter(t)
	request := localRequest(http.MethodPost, "/trigger/start")
	request.Header.Set("Sec-Fetch-Site", "cross-site")

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", recorder.Code)
	}
}

// A DNS rebinding page is "same-origin" for the browser, so only the Host
// header gives it away.
func TestRouterRejectsForeignHostEvenWhenSameOrigin(t *testing.T) {
	router := newTestRouter(t)
	request := localRequest(http.MethodPost, "/trigger/start")
	request.Host = "rebind.attacker.example:7171"
	request.Header.Set("Sec-Fetch-Site", "same-origin")

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", recorder.Code)
	}
}
