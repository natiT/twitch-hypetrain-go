package server

import (
	"context"
	"log"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
	"github.com/natiT/twitch-hypetrain-go/internal/twitch"
)

// buildTwitchControllerLocked wires a Twitch EventSub controller for the
// current config and generation, or returns nil until the streamer has
// entered their client ID on the setup page, so the rest of the app keeps
// working. The caller must hold app.mutex (or be the constructor).
func (app *appServer) buildTwitchControllerLocked() *twitch.Controller {
	cfg := app.config
	clientID := cfg.TwitchClientID
	if clientID == "" && twitch.MockEnabled() {
		clientID = "mock-client-id" // the mock server accepts any client ID
	}
	if clientID == "" {
		log.Printf("twitch: no client ID entered on the setup page yet; hype train integration disabled")
		return nil
	}
	authenticator, err := twitch.NewAuthenticator(clientID)
	if err != nil {
		log.Printf("twitch: %v; hype train integration disabled", err)
		return nil
	}

	generation := app.twitchGeneration
	return twitch.NewController(twitch.ControllerConfig{
		Authenticator:      authenticator,
		ClientID:           clientID,
		ContributorsPerCar: config.DefaultContributorsPerCar,
		MaxCars:            maxBodyCars,
		LeadSeats:          cfg.LeadRiders,
		InitialTokens: twitch.TokenSet{
			AccessToken:  cfg.TwitchAccessToken,
			RefreshToken: cfg.TwitchRefreshToken,
			UserID:       cfg.TwitchUserID,
			Login:        cfg.TwitchLogin,
		},
		Persist: func(tokens twitch.TokenSet) error { return app.persistTwitchTokens(generation, tokens) },
		OnState: func(state twitch.TrainState) { app.applyTrainState(generation, state) },
	})
}

// startTwitch runs the Twitch controller until ctx is cancelled. ctx is also
// kept as the parent for controllers created later by a client ID change.
func (app *appServer) startTwitch(ctx context.Context) {
	app.mutex.Lock()
	defer app.mutex.Unlock()
	app.twitchParentCtx = ctx
	app.runTwitchLocked()
}

// runTwitchLocked starts the current controller under its own cancelable
// context. No-op when the integration is off or startTwitch has not run yet.
// The caller must hold app.mutex.
func (app *appServer) runTwitchLocked() {
	if app.twitch == nil || app.twitchParentCtx == nil {
		return
	}
	runCtx, cancel := context.WithCancel(app.twitchParentCtx)
	app.twitchCancel = cancel
	go app.twitch.Run(runCtx)
}

func (app *appServer) currentTwitch() *twitch.Controller {
	app.mutex.Lock()
	defer app.mutex.Unlock()
	return app.twitch
}

// replaceTwitchClientID switches to the streamer's new client ID. Tokens
// belong to the client ID they were issued for, so the old login is revoked
// and cleared and the streamer authorizes again with the new ID.
func (app *appServer) replaceTwitchClientID(clientID string) error {
	previous := app.currentTwitch()
	if previous != nil {
		previous.Logout()
	}

	app.mutex.Lock()
	defer app.mutex.Unlock()

	if app.twitchCancel != nil {
		app.twitchCancel()
		app.twitchCancel = nil
	}
	app.twitchGeneration++

	app.config.TwitchClientID = clientID
	app.config.TwitchAccessToken = ""
	app.config.TwitchRefreshToken = ""
	app.config.TwitchUserID = ""
	app.config.TwitchLogin = ""

	app.twitch = app.buildTwitchControllerLocked()
	app.runTwitchLocked()
	return config.Save(app.configPath, app.config)
}

// persistTwitchTokens saves a new or cleared token set into the config file.
// Tokens from a replaced controller (older generation) are dropped so they
// cannot overwrite the cleared login.
func (app *appServer) persistTwitchTokens(generation int, tokens twitch.TokenSet) error {
	app.mutex.Lock()
	defer app.mutex.Unlock()
	if generation != app.twitchGeneration {
		return nil
	}
	app.config.TwitchAccessToken = tokens.AccessToken
	app.config.TwitchRefreshToken = tokens.RefreshToken
	app.config.TwitchUserID = tokens.UserID
	app.config.TwitchLogin = tokens.Login
	return config.Save(app.configPath, app.config)
}
