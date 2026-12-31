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
# Every page in every language: npm run test:languages in e2e, see languages.mjs
# The same for Firefox Developer Edition: npm run test:firefox in e2e, see firefox.mjs
```

`internal/detect` decides what a page is, `internal/library` holds the progress rules, `internal/meta` talks to the title services, `internal/trackers` to the connected ones, `extension` is plain JavaScript with no build step, and `frontend` is the React app.

### Languages

KeepTrack speaks the language of the browser. The web app, the extension and the server's messages share one word list per language, `extension/languages/<language>.json`, which goes from the English wording to the translation. Write texts in the code in English, inside `t('…')`, `<Words text="…">` for a sentence with links in it, or an element with `data-t` in the extension's pages. The server writes its messages in English, and the web app and the extension translate them.

- `node scripts/languages.mjs --missing` prints what the lists lack after a text was added or changed. `--tidy` removes what is no longer used. `make lint` fails while a list is incomplete.
- `{name}` and `<0>…</0>` have to stay in the translation, in whatever order suits the language. `{n}` decides on the plural, and `{nth}` on forms such as 1st and 2nd: give an object with the forms that the language has, such as `one`, `few` and `other`.
- For a new language, add its file and its name in `extension/translate.js`. Corrections from people who speak a language are very welcome.

### Design

The same thing looks the same on every page, because pages are put together from the components in `frontend/src/components/ui`, and these only use the scales in `frontend/src/styles/tokens.css`.

- **Sizes.** Take distances, text sizes, weights and corners from the tokens instead of a number of your own. The Customize page changes the tokens, so whatever skips them ignores what people chose. `extension/style.css` carries a copy of the values it needs.
- **Controls** are all `--control` high: buttons, fields, tabs, the menu. So they line up next to each other, and grow together on touch screens.
- **Buttons.** One `main` per card, form or dialog, for what most people came to do. `danger` for what deletes something for good. `quiet`, without a frame, where a button belongs to something else: tab strips, rows of a list, the head of a dialog. Plain for the rest. A button with only an icon is an `IconButton` with a label. The bin removes, the cross closes.
- **Building blocks.** `Section` for a part of a page, `List` and `ListRow` for rows with a name, a note below it and buttons at the end, `Actions` for buttons that belong together, `Notice` for something to know right now, `Field`, `Select` and `Check` in forms, `InlineForm` for one field with its button.
- **Room for other languages.** Labels can be twice as long as in English, and Arabic runs from right to left. Use `start` and `end` instead of `left` and `right`, and no fixed widths on anything with text.

`make lint` fails for buttons, selects and similar elements that are built by hand in a page.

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
