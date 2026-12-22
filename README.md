# KeepTrack

One self-hosted library for everything you watch: anime, TV shows, films, books, YouTube videos and any other page you would otherwise keep open as a tab. It shows the original cover art, remembers where you stopped on each site, and stays in step on all your devices.

## How progress is picked up

Your sites each have their own account, and most offer no way to read it from outside. KeepTrack therefore doesn't need those accounts. A browser extension reads the page you are on (title, season, episode) and the position of the video player, and reports that to your own server. It works the same on every site and never sees your passwords.

- The exact second is saved when you pause, leave the page or close the tab, and every 10 seconds in between.
- “Resume at 12:34” opens the page and jumps there. YouTube, Twitch, Vimeo and Netflix get their own start time links, which work on any device. On all other sites the extension moves the player, so the site has to be followed in the browser that opens the link.
- An episode counts as watched at 85% of its length. Its history entry still remembers where you stopped.
- Being on episode 7 marks 1 to 6 as watched. Going back to an old episode never lowers your progress.
- The same show on two sites is one item, with a link to each site.
- Each anime season is its own item, as on AniList. A TV show keeps all its seasons in one item.

## Install

You need Docker with Compose.

```sh
cp .env.example .env      # then set POSTGRES_PASSWORD in .env
docker compose up -d --build
```

Open `http://<server>:8080` and create your account straight away, because the first visitor gets to do that. If port 8080 is taken, change `KEEPTRACK_PORT` in `.env`.

To use a published image instead of building one, set `KEEPTRACK_IMAGE` in `.env` to one from the [releases](https://github.com/4nonX/keeptrack/releases), then run `docker compose pull` and `docker compose up -d --no-build`. While the repository is private, sign in first with `docker login ghcr.io` and a GitHub token that has the `read:packages` scope.

To reach KeepTrack from outside your home, put it behind a reverse proxy with HTTPS or a VPN. The proxy has to pass on `X-Forwarded-Proto` and must not buffer `/api/v1/events`.

## Connect a browser

Settings has the download, the steps and the connection code. The quickest way to connect: create the code in the browser you want to connect, leave that page open, open KeepTrack from the toolbar or the browser’s menu and choose “Connect”. Then:

- **Save your open tabs:** click the KeepTrack button, then “Save open tabs…”. Check the list and choose “Save and close tabs”.
- **Follow a site:** open an episode there, click the button and turn on “Follow my progress”. The browser asks for access to that site.
- **Correct a site that is read wrong:** in the same window, choose title, season or episode and click it on the page. KeepTrack remembers the spot for that site.

### Which browsers

| Browser | Extension |
| --- | --- |
| Vivaldi, Helium, Chrome, Edge, Brave (Chromium 121 or later) | Load the unpacked .zip folder. It stays installed. |
| Floorp | Install the .xpi in `about:addons`. It stays installed. Tested in Floorp 12.14.2, with no setting changed. |
| Other Firefox relatives (128 or later) | Install the .xpi after setting `xpinstall.signatures.required` to `false`. Tested in Firefox Developer Edition. A browser that ignores this setting needs the signed file, as the regular Firefox does. |
| Firefox, and Firefox for Android (142 or later) | Only keeps extensions signed by Mozilla. Upload the .xpi at [addons.mozilla.org/developers](https://addons.mozilla.org/developers/) with your own free account, choose “On your own”, and install the signed file you get back. Settings has the steps. |
| Titanium on Android | Choose the .zip under “Install from file” in the options of its built-in extension. No signing needed. Not tested on a phone yet. |
| Ladybird 2026.51 or later (macOS, Linux) | In `about:settings#advanced` turn on "Allow unsigned extensions". Then in `about:extensions`, "Install from file…", pick the .xpi, tick "I trust this extension" and choose "Add". If the file is not listed, rename it to end in `.zip`. |
| Anything else, such as Chrome or Vanadium on Android | Use the “Save to KeepTrack” bookmark from Settings. It saves the page and episode, but can't follow a video. |

Every browser gets its own connection code, and all of them share one library.

On Android, Chrome can install KeepTrack as an app when it is served over HTTPS. It then appears in the share menu, so you can share a page or video to it. On GrapheneOS that is reported not to work; there, use Titanium with the extension.

## Make it yours

Settings, then Customize: light or dark, six palettes, your own accent color, fonts, text size, corners, cover size, covers or list, the default sort order, and which sections the Watch page shows in which order. All devices share the look, unless you keep a separate one on a device. Your own CSS can change the rest. If that CSS ever hides something you need, open `/customize?plain`.

## Your sites

Sites lists every website your titles come from. Each name opens the front page of that site, and the number next to it shows your titles there.

## Bring in and connect other services

**Files.** The Import page reads the export files of Goodreads, StoryGraph, Letterboxd, IMDb and MyAnimeList, and public AniList lists by name. Importing a file again adds nothing twice. For the other direction, Connected services offers files for the import pages of Letterboxd and Goodreads.

**Connected services** are checked every half hour, and your own changes are sent within a minute or two.

| Service | Direction | What it needs |
| --- | --- | --- |
| AniList, MyAnimeList (anime) | both ways | your own free API app there, once |
| Trakt, Simkl (films, TV; Simkl also anime) | both ways | your own free API app there, once |
| Moviebase | both ways, through Trakt | Trakt connected here and turned on in Moviebase |
| Letterboxd (films) | reads your latest diary entries; sends through its import page | a public profile, and the extension for sending |
| Goodreads (books) | reads up to 100 books per shelf, without dates; sends through its import page | a public profile, and the extension for sending |

Letterboxd gives API access by request only, and Goodreads has closed its API and feeds, so both take changes only as a file on their import pages. The extension does that part: its toolbar button shows how many changes wait, “Send” opens the import page in your own browser with only the new titles filled in, and you confirm them there. If a title moved on in two places, the further progress wins. Nothing is ever deleted on the other side. The page explains each step, and sending can be turned off for each service. Access tokens are kept in your database and left out of backups.

## Where titles and covers come from

| Type | Source | Key needed |
| --- | --- | --- |
| Anime | AniList | no |
| TV shows | TVmaze (CC BY-SA) | no |
| Films | Cinemeta, or TMDB when `TMDB_API_KEY` is set | no / free |
| Books | Open Library | no |
| Videos | YouTube | no |
| Other pages | the page's own preview image | no |

The server sends these services the titles it looks up, and nothing else. Services you connect also get the changes you make, unless you turn that off. Covers are stored on your server. If a service is down, the item is saved anyway and looked up later.

## Look after it

- **Back up:** Settings has “Download backup”. The file holds the whole library.
- **Update:** replace the files, then run `docker compose up -d --build`. The database is migrated on start.
- **Forgot the password:** `docker compose exec app /keeptrack reset-password`
- **Logs:** `docker compose logs app`

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `POSTGRES_PASSWORD` | none | Database password, letters and digits |
| `KEEPTRACK_PORT` | `8080` | Port on the host |
| `KEEPTRACK_IMAGE` | `keeptrack:<version>`, built here | Uses a published image |
| `TMDB_API_KEY` | empty | Uses TMDB for films |
| `KEEPTRACK_ALLOW_PRIVATE_ADDRESSES` | `false` | Lets the server read pages on your own network |

## Develop

Go 1.27, Node 24 and PostgreSQL, or `nix develop`.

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

## Checks and releases

GitHub Actions runs `.github/workflows/checks.yml` on every push: the web app build and lint, the Go tests with PostgreSQL, the browser tests in Chromium and Firefox Developer Edition, the Docker image started with Compose, and the files of a release.

To release a version, write it into `frontend/package.json`, `frontend/package-lock.json`, `extension/manifest.json`, `Dockerfile` and `docker-compose.yml`, check them with `sh scripts/check-version.sh`, and push a tag:

```sh
git tag v1.8.0
git push origin v1.8.0
```

When all checks pass again for the tag, `release.yml` publishes the image for amd64 and arm64 to `ghcr.io/4nonx/keeptrack` and a GitHub release with the Linux programs and the browser extension (`scripts/build-release.sh`).
