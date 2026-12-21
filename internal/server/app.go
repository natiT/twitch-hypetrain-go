package server

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
	"github.com/natiT/twitch-hypetrain-go/internal/twitch"
)

// maxBodyCars caps CarCount so a stuck "add" button cannot flood the overlay
// DOM with thousands of nodes.
const maxBodyCars = 60

// overlayState is the complete picture the overlay needs to render itself. The
// server owns it, mutates it on every trigger and setting change, and pushes
// the whole struct to every connected overlay as one JSON SSE message. The
// overlay is a pure function of this state, so a fresh or reconnected overlay
// is correct as soon as it receives the first message.
// bodyRender is one body car the overlay should draw: which image (if any),
// and this slot's own spacing. Body car i uses bodies[i % len(bodies)]. Every
// configured slot is included even without an image, so its spacing still
// shows on the fallback rectangle and can be tuned before art is uploaded.
type bodyRender struct {
	Slot     string     `json:"slot"`     // /media slot name, e.g. "body2"
	HasImage bool       `json:"hasImage"` // false draws the .no-image fallback
	GapX     int        `json:"gapX"`     // horizontal gap to the car on its right
	OffsetY  int        `json:"offsetY"`  // vertical nudge
	Names    nameRender `json:"names"`    // where this slot's passenger names go
}

// passengerRender is one rider as the overlay draws it: the name and, below
// it, the last emote they wrote in chat ("" until they write one).
type passengerRender struct {
	Name     string `json:"name"`
	EmoteURL string `json:"emoteUrl"`
}

// nameRender is a config.NameLayout in the overlay's camelCase JSON.
type nameRender struct {
	FontSize  int          `json:"fontSize"`
	EmoteSize int          `json:"emoteSize"`
	Seats     []seatRender `json:"seats"` // seat i holds the car's i-th passenger
}

type seatRender struct {
	X int `json:"x"` // percent of the car width, center of the name
	Y int `json:"y"` // percent of the car height, center of the name
}

type overlayState struct {
	// Testing marks a train that contains fake riders from the setup page, so
	// the overlay labels it and it cannot pass for a real one on stream.
	Testing        bool                `json:"testing"`
	Running        bool                `json:"running"`
	IdleMotion     bool                `json:"idleMotion"` // cars wobble gently while shown
	CarCount       int                 `json:"carCount"`
	LeadImage      string              `json:"leadImage"`      // "lead" when an image is set, else ""
	LeadOffsetY    int                 `json:"leadOffsetY"`    // vertical offset of the lead car, may be negative
	LeadNames      nameRender          `json:"leadNames"`      // where the lead car's names go
	LeadPassengers []passengerRender   `json:"leadPassengers"` // riders of the lead car, starter first
	BodyPassengers [][]passengerRender `json:"bodyPassengers"` // riders per body car, index = body car index
	Bodies         []bodyRender        `json:"bodies"`         // the body slots in use (BodyCount), in order
}

// appServer holds everything the HTTP handlers share: the config and where to
// persist it, the uploaded-image directory, the live overlay state, and the
// set of connected SSE clients. One mutex guards all of it.
type appServer struct {
	mutex      sync.Mutex
	config     *config.Config
	configPath string
	dataDir    string
	state      overlayState
	clients    map[chan string]struct{}

	// sampleEmoteURLs supplies the test triggers' emotes; nil means only the
	// fallback emote (tests, which must not reach the network).
	sampleEmoteURLs func(ctx context.Context, twitchUserID string) []string

	// twitch is nil when no Twitch client ID is configured (integration off).
	// It is replaced when the streamer sets their own client ID, so handlers
	// read it through currentTwitch. twitchGeneration counts replacements;
	// callbacks from a replaced controller carry an old generation and are
	// ignored. See twitchlink.go.
	twitch           *twitch.Controller
	twitchGeneration int
	twitchParentCtx  context.Context // nil until startTwitch
	twitchCancel     context.CancelFunc
}

func newAppServer(cfg *config.Config, configPath string, dataDir string) *appServer {
	app := &appServer{
		config:     cfg,
		configPath: configPath,
		dataDir:    dataDir,
		clients:    make(map[chan string]struct{}),
	}
	app.refreshLayoutLocked()
	app.twitch = app.buildTwitchControllerLocked()
	return app
}

// applyTrainState pushes a hype train state change into the overlay state and
// broadcasts it, the same path the debug trigger buttons use. States from a
// replaced controller (older generation) are dropped.
func (app *appServer) applyTrainState(generation int, state twitch.TrainState) {
	app.mutex.Lock()
	if generation != app.twitchGeneration {
		app.mutex.Unlock()
		return
	}
	app.state.Testing = false
	app.state.Running = state.Running
	app.state.CarCount = clampInt(state.CarCount, 0, maxBodyCars)
	app.state.LeadPassengers, app.state.BodyPassengers = splitPassengers(state.CarPassengers)
	app.broadcastLocked()
	app.mutex.Unlock()
}

// splitPassengers separates the lead car's riders (index 0) from the body
// cars' and converts them to the overlay's shape.
func splitPassengers(carPassengers [][]twitch.Passenger) (lead []passengerRender, bodies [][]passengerRender) {
	if len(carPassengers) == 0 {
		return nil, nil
	}
	lead = toPassengerRenders(carPassengers[0])
	for _, passengers := range carPassengers[1:] {
		bodies = append(bodies, toPassengerRenders(passengers))
	}
	return lead, bodies
}

func toPassengerRenders(passengers []twitch.Passenger) []passengerRender {
	rendered := make([]passengerRender, 0, len(passengers))
	for _, passenger := range passengers {
		emoteURL := ""
		if passenger.Emote != nil {
			emoteURL = passenger.Emote.URL
		}
		rendered = append(rendered, passengerRender{Name: passenger.Name, EmoteURL: emoteURL})
	}
	return rendered
}

// refreshLayoutLocked copies everything the overlay draws from the config
// (images, spacing, name placement) into the overlay state. Call it after any
// config change, before broadcasting. The caller must hold app.mutex.
func (app *appServer) refreshLayoutLocked() {
	cfg := app.config
	app.state.LeadImage = ""
	if cfg.LeadImagePath != "" {
		app.state.LeadImage = "lead"
	}
	app.state.LeadOffsetY = cfg.LeadOffsetYPx
	app.state.IdleMotion = cfg.IdleMotion
	app.state.LeadNames = toNameRender(cfg.LeadNames)

	app.state.Bodies = nil
	for index, slot := range cfg.BodySlots[:cfg.BodyCount] {
		app.state.Bodies = append(app.state.Bodies, bodyRender{
			Slot:     bodySlotName(index),
			HasImage: slot.ImagePath != "",
			GapX:     slot.GapXPx,
			OffsetY:  slot.OffsetYPx,
			Names:    toNameRender(slot.Names),
		})
	}
}

func toNameRender(layout config.NameLayout) nameRender {
	rendered := nameRender{FontSize: layout.FontSizePx, EmoteSize: layout.EmoteSizePx}
	for _, seat := range layout.Seats {
		rendered.Seats = append(rendered.Seats, seatRender{X: seat.XPercent, Y: seat.YPercent})
	}
	return rendered
}

func bodySlotName(zeroBasedIndex int) string {
	return "body" + strconv.Itoa(zeroBasedIndex+1)
}

// bodySlotIndex parses "body3" into 2. ok is false for anything that is not a
// body slot in range 1..MaxBodyImages.
func bodySlotIndex(slot string) (index int, ok bool) {
	if !strings.HasPrefix(slot, "body") {
		return 0, false
	}
	number, err := strconv.Atoi(slot[len("body"):])
	if err != nil || number < 1 || number > config.MaxBodyImages {
		return 0, false
	}
	return number - 1, true
}

// stateMessageLocked marshals the current state to a JSON string. The caller
// must hold app.mutex.
func (app *appServer) stateMessageLocked() string {
	encoded, err := json.Marshal(app.state)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// broadcastLocked pushes the current state to every connected overlay. The
// caller must hold app.mutex.
func (app *appServer) broadcastLocked() {
	message := app.stateMessageLocked()
	for client := range app.clients {
		select {
		case client <- message:
		default:
			// Drop on a slow client rather than block the whole
			// broadcast. The overlay self-corrects on the next message.
		}
	}
}

func clampInt(value int, low int, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
