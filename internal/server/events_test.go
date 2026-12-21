package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
	"github.com/natiT/twitch-hypetrain-go/internal/twitch"
)

func newTestApp(t *testing.T) *appServer {
	t.Helper()
	dir := t.TempDir()
	return newAppServer(config.Default(), filepath.Join(dir, "config.json"), filepath.Join(dir, "data"))
}

func TestTriggerUpdatesState(t *testing.T) {
	app := newTestApp(t)

	cases := []struct {
		action   string
		wantRun  bool
		wantCars int
	}{
		{"start", true, 0},
		{"add", true, 1},
		{"add", true, 2},
		{"end", false, 2},
	}
	for _, testCase := range cases {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest("POST", "/trigger/"+testCase.action, nil)
		request.SetPathValue("action", testCase.action)
		app.handleTrigger(recorder, request)

		if recorder.Code != http.StatusNoContent {
			t.Fatalf("%s: status %d", testCase.action, recorder.Code)
		}
		if app.state.Running != testCase.wantRun || app.state.CarCount != testCase.wantCars {
			t.Fatalf("after %s: state=%+v", testCase.action, app.state)
		}
	}
}

func TestTriggerRejectsUnknownAction(t *testing.T) {
	app := newTestApp(t)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("POST", "/trigger/spin", nil)
	request.SetPathValue("action", "spin")

	app.handleTrigger(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", recorder.Code)
	}
}

func TestAddIsCappedAtMaxBodyCars(t *testing.T) {
	app := newTestApp(t)
	for i := 0; i < maxBodyCars+10; i++ {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest("POST", "/trigger/add", nil)
		request.SetPathValue("action", "add")
		app.handleTrigger(recorder, request)
	}
	if app.state.CarCount != maxBodyCars {
		t.Fatalf("CarCount = %d, want %d", app.state.CarCount, maxBodyCars)
	}
}

// TestStreamDeliversInitialThenChanges exercises the real SSE path end to end.
func TestStreamDeliversInitialThenChanges(t *testing.T) {
	app := newTestApp(t)
	app.state.LeadOffsetY = 42

	mux := http.NewServeMux()
	mux.HandleFunc("GET /events", app.handleStream)
	mux.HandleFunc("POST /trigger/{action}", app.handleTrigger)
	server := httptest.NewServer(mux)
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, "GET", server.URL+"/events", nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Errorf("closing response body: %v", closeErr)
		}
	}()
	reader := bufio.NewReader(response.Body)

	initial := readDataLine(t, reader)
	if !strings.Contains(initial, `"leadOffsetY":42`) || !strings.Contains(initial, `"running":false`) {
		t.Fatalf("initial frame: %s", initial)
	}

	if _, err := http.Post(server.URL+"/trigger/start", "", nil); err != nil {
		t.Fatal(err)
	}
	afterStart := readDataLine(t, reader)
	if !strings.Contains(afterStart, `"running":true`) {
		t.Fatalf("after start: %s", afterStart)
	}
}

func readDataLine(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("reading SSE stream: %v", err)
		}
		if strings.HasPrefix(line, "data: ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "data: "))
		}
	}
}

func TestTriggeredTrainIsMarkedAsTesting(t *testing.T) {
	app := newTestApp(t)
	request := httptest.NewRequest(http.MethodPost, "/trigger/start", nil)
	request.SetPathValue("action", "start")
	app.handleTrigger(httptest.NewRecorder(), request)
	if !app.state.Testing {
		t.Error("test trigger did not mark the train as testing")
	}

	app.applyTrainState(app.twitchGeneration, twitch.TrainState{Running: true})
	if app.state.Testing {
		t.Error("real Twitch train still marked as testing")
	}
}
