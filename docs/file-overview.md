# File overview

What each file in the project does. See
[testing-hypetrain.md](testing-hypetrain.md) for testing the hype train flow.

## cmd/

- **cmd/main.go**: entry point. Loads the config (`config/config.json` next to
  the executable), builds the router (which starts the Twitch connection) and
  runs the HTTP server until interrupted.

## internal/config/

- **config.go**: the config file structure (`Config`, `BodySlot`), defaults,
  loading and saving as JSON. `Save` writes atomically (temp file, `.bak`,
  rename), so a crash while writing never leaves a broken config.
  `normalize()` keeps `BodySlots` at exactly `MaxBodyImages` (10) entries.
- **names.go**: seat positions, name size and emote size per car image,
  including their limits.

## internal/server/

- **server.go**: routing (`NewRouter`). Registers all HTTP endpoints and serves
  the static files from `web/setup` and `web/overlay`.
- **app.go**: `appServer` holds the config, overlay state and connected SSE
  clients behind one mutex. `overlayState` is the JSON sent to the overlay.
- **events.go**: `GET /events` (Server-Sent Events stream to the overlay) and
  `POST /trigger/{action}` (the test buttons on the setup page).
- **uploads.go**: image upload, delete and serving (`POST /upload/{slot}`,
  `DELETE /media/{slot}`, `GET /media/{slot}`) and the spacing values
  (`GET/POST /overlay-config`).
- **names.go**, **bodycount.go**, **leadriders.go**, **motion.go**: one
  setup page setting endpoint each.
- **hostguard.go**: only accepts requests for loopback host names (protects
  against DNS rebinding).
- **twitchlink.go**: connects the server to the Twitch controller, stores
  tokens, changes the client ID.
- **twitch.go**: HTTP handlers for the Twitch login (Device Code Flow) and the
  client ID.

## internal/twitch/

- **controller.go**: keeps the EventSub WebSocket connection alive, refreshes
  tokens, reports the connection status and passes hype train state on.
  Reconnects with exponential backoff.
- **auth.go**, **device.go**, **devicecode.go**: token validation and refresh,
  and the Device Code Flow.
- **chat.go**, **emotes.go**, **seventv.go**, **sampleemotes.go**: chat emotes
  (Twitch and 7TV) and the random emotes of the test buttons.
- **hypetrain.go**: parses the EventSub payloads and `TrainTracker`, which
  counts distinct contributors and derives the number of cars.
- **mock.go**: switches to a local Twitch CLI mock server through
  `TWITCH_EVENTSUB_MOCK_URL`.
- **errors.go**: error types and messages shown on the setup page.

Files ending in `_test.go` test the file of the same name.

## web/

- **overlay/overlay.html**, **overlay.js**, **overlay.css**: the overlay used
  as an OBS Browser Source. Renders the train from each state message and
  animates arrival and departure.
- **setup/setup.html**, **setup.js**: the streamer's setup page (Twitch login,
  car images and spacing, testing section).
- **setup/name-editor.js**: drag and drop name placement, sizes and lead car
  seats.
- **embed.go**: embeds the web files into the binary.

## Other

- **.air.toml**: live reload configuration for `air`.
- **go.mod**, **go.sum**: Go module definition and dependency checksums.
