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

To add a language, copy `locales/en.toml` to `locales/<code>.toml`, translate the values, and add
the code to `languages` in `i18n.go`. `go test` checks that every key, plural form and
placeholder is there.

Most translations were made with Claude and still need a check by native speakers, so corrections are very welcome.

## Code

- Requires Go 1.27. CI runs `gofmt -l .`, `go vet ./...`, `go test -race ./...`, [staticcheck](https://staticcheck.dev) and
  [govulncheck](https://go.dev/doc/security/vuln/); run at least the first three before you push.
- Run it locally without devices:
  `IOWNCLOUD_MUXER=off IOWNCLOUD_DATA=./tmp/data IOWNCLOUD_BACKUPS=./tmp/backups go run .`, then open http://localhost:8080.
- Device features need the libimobiledevice tools and netmuxd on `PATH`. The Docker image has them: `docker build -t iowncloud .`
- The UI is server-rendered Go templates (`web/templates`) with htmx and Pico CSS. There is no Node build step.
- Every text the user sees goes through `locales/`. Add a new key to every locale file (`TestLocaleKeys` checks this). If you can't translate it, copy the English text; native speakers can fix it later.
- Keep a pull request to one topic. Describe what changed, why, and how you tested it.
- Write commit messages in English, as `fix: …`, `feat: …`, `docs: …` or `ci: …`.
- Dependencies are kept up to date by [Renovate](https://docs.renovatebot.com): one pull request a week, security
  fixes right away. The Dependency Dashboard issue lists what is pending. The weekly pull request for minor and
  patch updates is merged automatically once all checks pass; major updates and netmuxd wait for a review.
  `TestShoutrrrGenericJSON` guards the webhook format that Home Assistant automations rely on.

## Releases

Releases are cut from `master`:

1. Add a section `## vX.Y.Z (date)` to [CHANGELOG.md](CHANGELOG.md) in a pull request.
2. After the merge, tag the merge commit and push the tag: `git tag vX.Y.Z && git push origin vX.Y.Z`.

CI then tests the tag, publishes `ghcr.io/lvo12/iowncloud:X.Y.Z`, `:X.Y` and `:latest` for amd64 and arm64
with an SBOM and a signed provenance attestation, scans the image with Trivy, and creates the GitHub
release with the changelog section as its notes. A tag with a suffix, such as `v1.2.0-rc.1`, becomes
a pre-release and doesn't move `latest`.
