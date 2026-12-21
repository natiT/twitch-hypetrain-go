package server

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"strconv"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
	"github.com/natiT/twitch-hypetrain-go/internal/twitch"
)

// handleStream serves GET /events. It registers the client, immediately sends
// the current overlay state (so a fresh or reconnected overlay is correct
// without waiting for a trigger), then streams every later state change until
// the browser disconnects.
func (app *appServer) handleStream(writer http.ResponseWriter, request *http.Request) {
	flusher, streamable := writer.(http.Flusher)
	if !streamable {
		http.Error(writer, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	writer.Header().Set("Content-Type", "text/event-stream")
	writer.Header().Set("Cache-Control", "no-cache")
	writer.Header().Set("Connection", "keep-alive")

	messages := make(chan string, 8)

	app.mutex.Lock()
	app.clients[messages] = struct{}{}
	initialState := app.stateMessageLocked()
	app.mutex.Unlock()

	defer func() {
		app.mutex.Lock()
		delete(app.clients, messages)
		app.mutex.Unlock()
	}()

	if writeErr := writeEvent(writer, flusher, initialState); writeErr != nil {
		return
	}

	for {
		select {
		case <-request.Context().Done():
			return
		case message := <-messages:
			if writeErr := writeEvent(writer, flusher, message); writeErr != nil {
				return
			}
		}
	}
}

// writeEvent sends one SSE data frame. A write error means the browser is
// gone, so the caller ends the stream; that is a normal disconnect, not
// something to log.
func writeEvent(writer http.ResponseWriter, flusher http.Flusher, message string) error {
	if _, writeErr := fmt.Fprintf(writer, "data: %s\n\n", message); writeErr != nil {
		return writeErr
	}
	flusher.Flush()
	return nil
}

// handleTrigger serves POST /trigger/{action} for the setup page's debug
// buttons (and, later, the Twitch event webhook).
func (app *appServer) handleTrigger(writer http.ResponseWriter, request *http.Request) {
	action := request.PathValue("action")

	// Fetched before locking: the first load goes over the network.
	var emoteURLs []string
	if action == "start" || action == "add" {
		emoteURLs = app.loadSampleEmoteURLs(request)
	}

	app.mutex.Lock()
	switch action {
	case "start":
		app.state.Testing = true
		app.state.Running = true
		app.state.CarCount = 0
		app.state.LeadPassengers = samplePassengers(1, app.config.LeadRiders, emoteURLs)
		app.state.BodyPassengers = nil
	case "add":
		if app.state.CarCount < maxBodyCars {
			app.state.Testing = true
			app.state.CarCount++
			app.state.BodyPassengers = append(app.state.BodyPassengers, samplePassengers(
				app.config.LeadRiders+(app.state.CarCount-1)*config.DefaultContributorsPerCar+1,
				config.DefaultContributorsPerCar, emoteURLs))
		}
	case "end":
		app.state.Running = false
	default:
		app.mutex.Unlock()
		http.Error(writer, "unknown action: "+action, http.StatusBadRequest)
		return
	}
	app.broadcastLocked()
	app.mutex.Unlock()

	writer.WriteHeader(http.StatusNoContent)
}

func (app *appServer) loadSampleEmoteURLs(request *http.Request) []string {
	if app.sampleEmoteURLs == nil {
		return nil
	}
	app.mutex.Lock()
	twitchUserID := app.config.TwitchUserID
	app.mutex.Unlock()
	return app.sampleEmoteURLs(request.Context(), twitchUserID)
}

// sampleEmoteID is Twitch's global "Kappa" emote, the fallback when no 7TV
// emotes could be loaded.
const sampleEmoteID = "25"

// samplePassengers fills a car with placeholder riders for the debug
// triggers, so the preview shows where names and emotes land. firstNumber is
// the number in the first rider's name. Each rider gets a random one of
// emoteURLs.
func samplePassengers(firstNumber int, riderCount int, emoteURLs []string) []passengerRender {
	passengers := make([]passengerRender, riderCount)
	for seat := range passengers {
		emoteURL := twitch.TwitchEmoteURL(sampleEmoteID)
		if len(emoteURLs) > 0 {
			emoteURL = emoteURLs[rand.IntN(len(emoteURLs))]
		}
		passengers[seat] = passengerRender{
			Name:     "User " + strconv.Itoa(firstNumber+seat),
			EmoteURL: emoteURL,
		}
	}
	return passengers
}
