package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/natiT/twitch-hypetrain-go/internal/twitch"
)

// handleTwitchAuthStart serves POST /twitch/auth/start: it kicks off a Device
// Code Flow and returns the code and URL the streamer must visit.
func (app *appServer) handleTwitchAuthStart(writer http.ResponseWriter, request *http.Request) {
	controller := app.currentTwitch()
	if controller == nil {
		http.Error(writer, "enter your Twitch client ID first", http.StatusServiceUnavailable)
		return
	}

	prompt, err := controller.StartDeviceAuth()
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadGateway)
		return
	}

	writeJSON(writer, prompt)
}

// handleTwitchAuthStatus serves GET /twitch/auth/status for the setup page's
// poller.
func (app *appServer) handleTwitchAuthStatus(writer http.ResponseWriter, request *http.Request) {
	controller := app.currentTwitch()
	if controller == nil {
		writeJSON(writer, twitch.Status{State: twitch.StateDisabled})
		return
	}
	writeJSON(writer, controller.Status())
}

// handleTwitchLogout serves POST /twitch/auth/logout: revoke and forget the
// stored token.
func (app *appServer) handleTwitchLogout(writer http.ResponseWriter, request *http.Request) {
	controller := app.currentTwitch()
	if controller == nil {
		http.Error(writer, "enter your Twitch client ID first", http.StatusServiceUnavailable)
		return
	}
	controller.Logout()
	writer.WriteHeader(http.StatusNoContent)
}

// clientIDPattern matches Twitch client IDs (30 lowercase letters/digits
// today; a little slack in case Twitch changes the length).
var clientIDPattern = regexp.MustCompile(`^[a-z0-9]{10,64}$`)

type clientIDInfo struct {
	ClientID string `json:"clientId"` // the streamer's client ID, "" until entered
}

// handleGetTwitchClientID serves GET /twitch/client-id for the setup field.
func (app *appServer) handleGetTwitchClientID(writer http.ResponseWriter, request *http.Request) {
	app.mutex.Lock()
	override := app.config.TwitchClientID
	app.mutex.Unlock()
	writeJSON(writer, clientIDInfo{ClientID: override})
}

// handleSetTwitchClientID serves POST /twitch/client-id (form field
// "clientId", required). Every streamer registers their own Twitch app and
// enters its client ID here. Changing it logs the streamer out, because Twitch
// tokens only work with the client ID that issued them.
func (app *appServer) handleSetTwitchClientID(writer http.ResponseWriter, request *http.Request) {
	clientID := strings.TrimSpace(request.FormValue("clientId"))
	if clientID == "" {
		http.Error(writer, "a Twitch client ID is required", http.StatusBadRequest)
		return
	}
	if !clientIDPattern.MatchString(clientID) {
		http.Error(writer, "a Twitch client ID is 30 lowercase letters and digits", http.StatusBadRequest)
		return
	}

	app.mutex.Lock()
	unchanged := clientID == app.config.TwitchClientID
	app.mutex.Unlock()
	if unchanged {
		writer.WriteHeader(http.StatusNoContent)
		return
	}

	if replaceErr := app.replaceTwitchClientID(clientID); replaceErr != nil {
		http.Error(writer, "could not save config: "+replaceErr.Error(), http.StatusInternalServerError)
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}

func writeJSON(writer http.ResponseWriter, payload any) {
	writer.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(writer).Encode(payload); err != nil {
		http.Error(writer, "could not encode response: "+err.Error(), http.StatusInternalServerError)
	}
}
