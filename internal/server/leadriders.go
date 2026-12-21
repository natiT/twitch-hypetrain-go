package server

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
)

// handleSetLeadRiders serves POST /lead-riders (form field "count"): how many
// contributors ride on the lead car.
func (app *appServer) handleSetLeadRiders(writer http.ResponseWriter, request *http.Request) {
	count, parseErr := strconv.Atoi(request.FormValue("count"))
	if parseErr != nil || count < 1 || count > config.DefaultContributorsPerCar {
		http.Error(writer, fmt.Sprintf("count must be an integer from 1 to %d", config.DefaultContributorsPerCar), http.StatusBadRequest)
		return
	}

	app.mutex.Lock()
	defer app.mutex.Unlock()

	app.config.LeadRiders = count
	if app.twitch != nil {
		app.twitch.SetLeadSeats(count)
	}

	if saveErr := config.Save(app.configPath, app.config); saveErr != nil {
		http.Error(writer, "could not save config: "+saveErr.Error(), http.StatusInternalServerError)
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}
