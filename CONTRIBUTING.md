# Contributing

Thanks for helping. Issues and pull requests are welcome, from a typo in a translation to a new feature.

Have a question? Ask it in [Discussions](https://github.com/lvo12/iowncloud/discussions/categories/q-a).
Everyone who takes part follows the [code of conduct](CODE_OF_CONDUCT.md).

## Reporting a problem

Open an issue with the **Bug report** form. It asks for what helps most:

- the iowncloud version (bottom of every page);
- the device model and iOS version;
- how the device is connected;
- the job log (*Activity* → the job → *Log*);
- the container log (`docker logs iowncloud --tail 100`).

Never post pairing files, passwords or tokens. For security problems, see [SECURITY.md](SECURITY.md).

## Translations

Each language is one file in [`locales/`](locales). To fix a text:

1. Edit the value in `locales/<code>.toml`. You can do this right on GitHub (the pencil icon).
2. Open a pull request.

You don't need Go: CI checks that every key, plural form and placeholder is still there. Keep placeholders such as `{{.Device}}` exactly as they are.

Adding a language is described in the README under [Languages](README.md#languages). Most translations were made with Claude and still need a check by native speakers, so corrections are very welcome.

## Code

- Requires Go 1.27. CI runs `go vet ./...` and `go test ./...`; run both before you push, and format with `gofmt`.
- Run it locally without devices:
  `IOWNCLOUD_MUXER=off IOWNCLOUD_DATA=./tmp/data IOWNCLOUD_BACKUPS=./tmp/backups go run .`, then open http://localhost:8080.
- Device features need the libimobiledevice tools and netmuxd on `PATH`. The Docker image has them: `docker build -t iowncloud .`
- The UI is server-rendered Go templates (`web/templates`) with htmx and Pico CSS. There is no Node build step.
- Every text the user sees goes through `locales/`. Add a new key to every locale file (`TestLocaleKeys` checks this). If you can't translate it, copy the English text; native speakers can fix it later.
- Keep a pull request to one topic. Describe what changed, why, and how you tested it.
- Write commit messages in English, as `fix: …`, `feat: …`, `docs: …` or `ci: …`.

## Releases

Releases are cut from `master`:

1. Update [CHANGELOG.md](CHANGELOG.md).
2. Create a release `vX.Y.Z` on GitHub.

CI then publishes `ghcr.io/lvo12/iowncloud:X.Y.Z`, `:X.Y` and `:latest` for amd64 and arm64.
