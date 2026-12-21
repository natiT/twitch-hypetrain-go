package server

import (
	"net/http"
	"strconv"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
)

// handleSetIdleMotion serves POST /idle-motion (form field "enabled", "true"
// or "false"): whether the cars wobble gently while the train is shown.
func (app *appServer) handleSetIdleMotion(writer http.ResponseWriter, request *http.Request) {
	enabled, parseErr := strconv.ParseBool(request.FormValue("enabled"))
	if parseErr != nil {
		http.Error(writer, "enabled must be true or false", http.StatusBadRequest)
		return
	}

	app.mutex.Lock()
	defer app.mutex.Unlock()

	app.config.IdleMotion = enabled
	app.refreshLayoutLocked()

	if saveErr := config.Save(app.configPath, app.config); saveErr != nil {
		http.Error(writer, "could not save config: "+saveErr.Error(), http.StatusInternalServerError)
		return
	}
	app.broadcastLocked()
	writer.WriteHeader(http.StatusNoContent)
}
