package server

import (
	"context"
	"net/http"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
	"github.com/natiT/twitch-hypetrain-go/internal/twitch"
	"github.com/natiT/twitch-hypetrain-go/web"
)

// NewRouter builds the HTTP handler and starts the Twitch connection, which
// runs until ctx is cancelled.
//
// Two guards keep other websites the streamer has open away from the API:
// http.CrossOriginProtection rejects cross-site POST/DELETE requests, and
// requireLocalHost rejects every request whose Host is not a loopback name,
// which stops DNS rebinding (a foreign domain re-pointed at 127.0.0.1 counts
// as "same origin" for the browser and would pass the first guard).
func NewRouter(ctx context.Context, cfg *config.Config, configPath string, dataDir string) http.Handler {
	mux := http.NewServeMux()
	app := newAppServer(cfg, configPath, dataDir)
	app.sampleEmoteURLs = twitch.NewSampleEmotes().URLs
	app.startTwitch(ctx)

	mux.HandleFunc("GET /events", app.handleStream)
	mux.HandleFunc("POST /trigger/{action}", app.handleTrigger)
	mux.HandleFunc("POST /twitch/auth/start", app.handleTwitchAuthStart)
	mux.HandleFunc("GET /twitch/auth/status", app.handleTwitchAuthStatus)
	mux.HandleFunc("POST /twitch/auth/logout", app.handleTwitchLogout)
	mux.HandleFunc("GET /twitch/client-id", app.handleGetTwitchClientID)
	mux.HandleFunc("POST /twitch/client-id", app.handleSetTwitchClientID)
	mux.HandleFunc("GET /overlay-config", app.handleGetOverlayConfig)
	mux.HandleFunc("POST /overlay-config", app.handleSetOverlayConfig)
	mux.HandleFunc("POST /upload/{slot}", app.handleUpload)
	mux.HandleFunc("GET /media/{slot}", app.handleMedia)
	mux.HandleFunc("POST /name-layout/{slot}", app.handleSetNameLayout)
	mux.HandleFunc("POST /lead-riders", app.handleSetLeadRiders)
	mux.HandleFunc("POST /body-count", app.handleSetBodyCount)
	mux.HandleFunc("POST /idle-motion", app.handleSetIdleMotion)
	mux.HandleFunc("DELETE /media/{slot}", app.handleDeleteMedia)

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/setup/", http.StatusFound)
	})
	mux.HandleFunc("GET /setup/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/setup/setup.html", http.StatusFound)
	})
	// The embedded FS mirrors the URL layout (setup/…, overlay/…), so the
	// request path maps onto it directly.
	staticFiles := http.FileServerFS(web.Files)
	mux.Handle("GET /setup/{file}", staticFiles)
	mux.Handle("GET /setup/img/{file}", staticFiles)

	mux.HandleFunc("GET /overlay/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/overlay/overlay.html", http.StatusFound)
	})
	mux.Handle("GET /overlay/{file}", staticFiles)

	return requireLocalHost(http.NewCrossOriginProtection().Handler(mux))
}
