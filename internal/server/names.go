package server

import (
	"encoding/json"
	"net/http"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
)

const maxNameLayoutBodyBytes = 4 << 10 // a layout is a few dozen bytes of JSON

// slotNameLayoutLocked returns the config name layout for "lead" or
// "body1".."body10", or nil for an unknown slot. The caller must hold
// app.mutex.
func (app *appServer) slotNameLayoutLocked(slot string) *config.NameLayout {
	if slot == "lead" {
		return &app.config.LeadNames
	}
	index, ok := bodySlotIndex(slot)
	if !ok {
		return nil
	}
	return &app.config.BodySlots[index].Names
}

// handleSetNameLayout serves POST /name-layout/{slot} with a JSON nameRender
// body: where the setup page's editor placed each passenger name. Values are
// clamped, and missing or extra seats are padded or trimmed to one per
// contributor.
func (app *appServer) handleSetNameLayout(writer http.ResponseWriter, request *http.Request) {
	slot := request.PathValue("slot")

	request.Body = http.MaxBytesReader(writer, request.Body, maxNameLayoutBodyBytes)
	var submitted nameRender
	if decodeErr := json.NewDecoder(request.Body).Decode(&submitted); decodeErr != nil {
		http.Error(writer, "invalid name layout: "+decodeErr.Error(), http.StatusBadRequest)
		return
	}

	app.mutex.Lock()
	defer app.mutex.Unlock()

	layout := app.slotNameLayoutLocked(slot)
	if layout == nil {
		http.Error(writer, "unknown slot: "+slot, http.StatusBadRequest)
		return
	}
	*layout = fromNameRender(submitted)
	layout.Normalize()
	app.refreshLayoutLocked()

	if saveErr := config.Save(app.configPath, app.config); saveErr != nil {
		http.Error(writer, "could not save config: "+saveErr.Error(), http.StatusInternalServerError)
		return
	}
	app.broadcastLocked()
	writer.WriteHeader(http.StatusNoContent)
}

func fromNameRender(rendered nameRender) config.NameLayout {
	layout := config.NameLayout{FontSizePx: rendered.FontSize, EmoteSizePx: rendered.EmoteSize}
	for _, seat := range rendered.Seats {
		layout.Seats = append(layout.Seats, config.SeatPosition{XPercent: seat.X, YPercent: seat.Y})
	}
	return layout
}
