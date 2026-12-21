package server

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
)

// handleSetBodyCount serves POST /body-count (form field "count"): how many
// body image slots the overlay cycles through. Slots beyond the count keep
// their image and settings, so raising the count again restores them.
func (app *appServer) handleSetBodyCount(writer http.ResponseWriter, request *http.Request) {
	count, parseErr := strconv.Atoi(request.FormValue("count"))
	if parseErr != nil || count < 1 || count > config.MaxBodyImages {
		http.Error(writer, fmt.Sprintf("count must be an integer from 1 to %d", config.MaxBodyImages), http.StatusBadRequest)
		return
	}

	app.mutex.Lock()
	defer app.mutex.Unlock()

	app.config.BodyCount = count
	app.refreshLayoutLocked()

	if saveErr := config.Save(app.configPath, app.config); saveErr != nil {
		http.Error(writer, "could not save config: "+saveErr.Error(), http.StatusInternalServerError)
		return
	}
	app.broadcastLocked()
	writer.WriteHeader(http.StatusNoContent)
}
