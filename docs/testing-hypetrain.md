# Testing the hype train overlay

There are two ways to test, depending on how much of the pipeline you want to
exercise:

| Path | Exercises | Needs |
| --- | --- | --- |
| A – debug triggers | overlay rendering only | nothing |
| B – Twitch CLI mock | EventSub parsing, contributor tracking, the websocket client, the SSE broadcast | Twitch CLI |

Path B is the real test of the Twitch integration. Path A is a quick visual
check.

---

## Install the Twitch CLI

The [Twitch CLI](https://dev.twitch.tv/docs/cli/) ships a mock EventSub
WebSocket server, so no Twitch account or real hype train is required.

**Linux** (release asset names carry the version, so resolve it first)

```sh
tag=$(curl -s https://api.github.com/repos/twitchdev/twitch-cli/releases/latest | grep -Po '"tag_name": "\Kv[0-9.]+')
ver=${tag#v}
curl -sL -o /tmp/twitch-cli.tar.gz \
  "https://github.com/twitchdev/twitch-cli/releases/download/${tag}/twitch-cli_${ver}_Linux_x86_64.tar.gz"
tar xzf /tmp/twitch-cli.tar.gz -C /tmp
install -m 0755 /tmp/twitch-cli_*/twitch ~/.local/bin/twitch
twitch version
```

**Windows** – `scoop install twitch-cli` or `winget install --id Twitch.TwitchCLI`,
or download the `Windows_x86_64` zip from the releases page and put `twitch.exe`
on `PATH`.

**macOS** – `brew install twitchdev/twitch/twitch-cli`.

No `twitch configure` / API credentials are needed for the mock server.

---

## Path B – Twitch CLI mock server (full pipeline)

The app can point its EventSub client at a local mock server instead of Twitch
when `TWITCH_EVENTSUB_MOCK_URL` is set. In that mode it skips Twitch login
entirely and uses a fixed broadcaster ID (`TWITCH_MOCK_USER_ID`, default
`1337`).

### 1. Start the mock EventSub server (terminal 1)

```sh
twitch event websocket start-server
```

It listens on `ws://127.0.0.1:8080/ws` and prints every client connection and
forwarded event.

### 2. Start the overlay app in mock mode (terminal 2)

```sh
cd <repo root>
TWITCH_EVENTSUB_MOCK_URL=http://127.0.0.1:8080 \
TWITCH_MOCK_USER_ID=1337 \
go run ./cmd
```

Check it connected:

```sh
curl -s localhost:7171/twitch/auth/status
# {"state":"connected","login":"mock_broadcaster","detail":"listening for hype train events"}
```

The setup page (`http://localhost:7171/setup/setup.html`) shows
*"Connected (as mock_broadcaster)"* and the Authorize button is hidden.

### 3. Watch the overlay

Open `http://localhost:7171/overlay/overlay.html`, or watch the raw state
stream:

```sh
curl -sN localhost:7171/events
```

### 4. Fire hype train events (terminal 3)

```sh
twitch event trigger channel.hype_train.begin    -T websocket -t 1337
twitch event trigger channel.hype_train.progress -T websocket -t 1337
twitch event trigger channel.hype_train.progress -T websocket -t 1337
twitch event trigger channel.hype_train.end      -T websocket -t 1337
```

`-t 1337` must match `TWITCH_MOCK_USER_ID`. `-T websocket` forwards to the mock
server started in step 1.

### Expected behaviour

- The train **arrives from the left** and docks at the right edge; on `end` it
  pulls away forward, off the right edge.
- The **lead car carries the starter** — the top contributor at `begin`. Their
  name is drawn at the lead car's first seat (`leadPassengers` in the state).
  Seat positions and font size are placed per image on the setup page.
- The lead car holds the first one or two contributors (*Riders on lead car*);
  every further pair of distinct
  contributors adds one **body car** (`DefaultContributorsPerCar` = 2).

Each `trigger` produces a payload with two contributors and the CLI randomises
their user IDs every time, so contributors accumulate across triggers:

```
begin              -> running:true  carCount:0   (2 contributors: lead only)
progress           -> running:true  carCount:1   (4 contributors)
progress           -> running:true  carCount:2   (6 contributors)
end                -> running:false carCount:3   (8 contributors)
```

`carCount` is the body-car count, capped at `maxBodyCars` (60). A fresh `begin`
resets the contributor set and the starter, so the next train starts over.

The setup page's **Start Hypetrain / Add Car** debug buttons fill each car
with placeholder riders ("User 1", "User 2", …) and random 7TV emotes
(Twitch "Kappa" if 7TV is unreachable). Test trains carry a *TESTING
HYPETRAIN* watermark.

### Chat emotes

Below each name the overlay shows the last emote that rider wrote in chat:
Twitch emotes and 7TV emotes (the channel's 7TV set plus the 7TV global set,
reloaded every 10 minutes). This needs the `user:read:chat` scope: tokens
authorized before it was added keep working for the hype train, and the setup
page then says *chat emotes off* until you log out and authorize again.

The Twitch CLI mock server has no `channel.chat.message` event, so emotes
cannot be exercised in mock mode; the debug buttons' sample emote and the unit
tests in `internal/twitch/emotes_test.go` cover them.

> The Twitch CLI mock only implements hype train **v1** subscriptions, so the
> app requests v1 in mock mode and v2 against real Twitch. The fields the
> overlay uses (`level`, `total`, `progress`, `goal`, `top_contributions`) are
> identical in both, so the behaviour is the same.

### Other useful CLI options

```sh
# repeat an event 5 times in one go
twitch event trigger channel.hype_train.progress -T websocket -t 1337 -c 5

# send to one specific connected client
twitch event websocket start-server            # note the session id it prints
twitch event trigger channel.hype_train.begin -T websocket -t 1337 --session <id>

# force a server-side reconnect to test the client's reconnect handling
twitch event websocket reconnect
```

---

## Path A – debug triggers (overlay rendering only)

No CLI, no Twitch. The setup page has **Start Hypetrain / Add Car / End
Hypetrain** buttons under *Testing*, or hit the endpoint directly:

```sh
curl -X POST localhost:7171/trigger/start
curl -X POST localhost:7171/trigger/add
curl -X POST localhost:7171/trigger/add
curl -X POST localhost:7171/trigger/end
```

This drives `carCount` directly and does not touch the Twitch code path.

---

## Testing against real Twitch

1. Register your own Twitch app at <https://dev.twitch.tv/console/apps>
   (client type **Public**, **Device Code Flow** enabled; the redirect URL
   field is required by the form but unused, e.g. `http://localhost`). There
   is no built-in client ID: every streamer enters their own.

2. Open the setup page, paste the app's client ID in step 1 and save. Then
   click **Authorize Twitch**, open the shown link, enter the code, approve.
   Status flips to *connected*.

3. A real hype train on your channel now drives the overlay. Tokens are stored
   in `config/config.json` (mode `0600`) and refreshed automatically.

---

## Troubleshooting

| Symptom | Cause / fix |
| --- | --- |
| status `disabled` | No client ID saved on the setup page (and no `TWITCH_EVENTSUB_MOCK_URL`). Enter it in step 1. |
| status `error`, `invalid transport and auth combination` | Real Twitch rejects the token (wrong user, missing `channel:read:hype_train`). Re-authorize. |
| `The combination of values in the type and version fields is not valid` | Talking v2 to the CLI mock. Only happens if mock mode is bypassed; make sure `TWITCH_EVENTSUB_MOCK_URL` is set. |
| trigger runs but overlay does not move | `-t` value ≠ `TWITCH_MOCK_USER_ID`, or `-T websocket` missing, or the mock server (terminal 1) is not running. |
| `bind: address already in use` | Another copy of the app (or something else) holds port 7171. Stop it or change `port` in `config/config.json`. |
