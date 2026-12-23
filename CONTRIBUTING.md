# Contributing

Bug reports, ideas and pull requests are welcome. For a larger change, please open an issue first, so that nobody builds something that does not fit. Report security problems privately, as [SECURITY.md](SECURITY.md) describes.

A site that KeepTrack reads wrong is worth an issue. Say what the tab title and the address look like, and which title, season and episode it should have found.

## Build and test

Go 1.27, Node 24 and PostgreSQL.

```sh
make build
KEEPTRACK_TEST_DATABASE_URL=postgres://… make test
make lint
E2E_DATABASE_URL=postgres://… make e2e   # empties that database, needs Chromium from Playwright
# The Customize page: npm run test:look in e2e, see look.mjs
# Connected services and file import, against stand-ins: npm run test:connect in e2e, see connect.mjs
# The same for Firefox Developer Edition: npm run test:firefox in e2e, see firefox.mjs
```

`internal/detect` decides what a page is, `internal/library` holds the progress rules, `internal/meta` talks to the title services, `internal/trackers` to the connected ones, `extension` is plain JavaScript with no build step, and `frontend` is the React app.

Before you open a pull request, run `make build`, `make test` and `make lint`. Add a test for what you change, and a line under “Unreleased” in [CHANGELOG.md](CHANGELOG.md) if people using KeepTrack will notice it.

If you add or update a dependency that ends up in the web app or the server, update its license text in `frontend/public/licenses.txt`.

By contributing, you agree that your work is published under the project's [license](LICENSE).

## Checks and releases

GitHub Actions runs `.github/workflows/checks.yml` on every push: the web app build and lint, the Go tests with PostgreSQL, the browser tests in Chromium and Firefox Developer Edition, and the Docker image started with Compose.

To release a version, write it into `frontend/package.json`, `frontend/package-lock.json`, `extension/manifest.json`, `Dockerfile`, `docker-compose.yml` and `.env.example`, check them with `sh scripts/check-version.sh`, give the version its own heading in `CHANGELOG.md`, and push a tag:

```sh
git tag v1.8.0
git push origin v1.8.0
```

When all checks pass again for the tag, `release.yml` publishes the image to `ghcr.io/4nonx/keeptrack` and a GitHub release with that part of the changelog.
