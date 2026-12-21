# KeepTrack

One self-hosted library for everything you watch: anime, TV shows, films, YouTube videos and any other page you would otherwise keep open as a tab. It shows the original cover art, remembers where you stopped on each site, and stays in step on all your devices.

## How progress is picked up

Your sites each have their own account, and most offer no way to read it from outside. KeepTrack therefore doesn't need those accounts. A browser extension reads the page you are on (title, season, episode) and the position of the video player, and reports that to your own server. It works the same on every site and never sees your passwords.

- An episode counts as watched at 85% of its length.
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

To reach KeepTrack from outside your home, put it behind a reverse proxy with HTTPS or a VPN. The proxy has to pass on `X-Forwarded-Proto` and must not buffer `/api/v1/events`.

## Connect a browser

Settings has the download, the steps and the connection code. Then:

- **Save your open tabs:** click the KeepTrack button, then “Save open tabs…”. Check the list and choose “Save and close tabs”.
- **Follow a site:** open an episode there, click the button and turn on “Follow my progress”. The browser asks for access to that site.
- **Correct a site that is read wrong:** in the same window, choose title, season or episode and click it on the page. KeepTrack remembers the spot for that site.

Chrome, Edge, Brave and Vivaldi (version 121 or later) keep the extension installed. Release builds of Firefox only keep signed extensions, so there it is gone after a restart until you sign it with your own Mozilla account (`web-ext sign --channel unlisted`).

On Android, Chrome can install KeepTrack as an app when it is served over HTTPS. It then appears in the share menu, so you can share a page or video to it.

## Where titles and covers come from

| Type | Source | Key needed |
| --- | --- | --- |
| Anime | AniList | no |
| TV shows | TVmaze (CC BY-SA) | no |
| Films | Cinemeta, or TMDB when `TMDB_API_KEY` is set | no / free |
| Videos | YouTube | no |
| Other pages | the page's own preview image | no |

The server sends these services the titles it looks up, and nothing else. Covers are stored on your server. If a service is down, the item is saved anyway and looked up later.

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
| `TMDB_API_KEY` | empty | Uses TMDB for films |
| `KEEPTRACK_ALLOW_PRIVATE_ADDRESSES` | `false` | Lets the server read pages on your own network |

## Develop

Go 1.27, Node 24 and PostgreSQL, or `nix develop`.

```sh
make build
KEEPTRACK_TEST_DATABASE_URL=postgres://… make test
make lint
E2E_DATABASE_URL=postgres://… make e2e   # empties that database, needs Chromium from Playwright
```

`internal/detect` decides what a page is, `internal/library` holds the progress rules, `internal/meta` talks to the title services, `extension` is plain JavaScript with no build step, and `frontend` is the React app.
