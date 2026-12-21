# Twitch Hype Train Overlay

A local OBS overlay that shows a Twitch hype train as a train: every group of
contributors adds a car, with their names and last chat emote (Twitch and 7TV).

## Tested on

Tested under Linux. But since its go and no OS specific functions needed as iam aware of it should also run on Windows. Please let me know if not

## Run

### Download

Get the download from the
[latest release](https://github.com/natiT/twitch-hypetrain-go/releases/latest):
on Windows start `hypetrain-overlay.exe`, on Linux unpack the `.tar.gz` and
start `hypetrain-overlay`.
The binaries are not signed, so Windows may show a SmartScreen warning.

### Build it yourself

```sh
go run ./cmd
```

Open <http://localhost:7171/setup/setup.html>, enter your own Twitch client ID,
authorize, upload your car images and add the overlay URL as an OBS Browser
Source.

Config (including Twitch tokens) is stored in `config/config.json` next to the
executable, so use a built binary to keep it between runs:

```sh
go build -o ./tmp/main.exe ./cmd && ./tmp/main.exe
```

## Develop

```sh
go test ./...
golangci-lint run
```

See [docs/testing-hypetrain.md](docs/testing-hypetrain.md) for testing with the
Twitch CLI mock server.

## License

[MIT](LICENSE)

## Authorship

This project was co-authored with Claude. The code is checked by a human.

## Release

Push a version tag to build the Linux and Windows downloads:

```sh
git tag v1.0.0
git push origin v1.0.0
```
