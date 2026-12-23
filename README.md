<img src="frontend/public/icon.svg" width="72" alt="KeepTrack logo">

# KeepTrack

**See how far you are in everything you watch and read, across all your sites, instead of keeping a pile of open tabs.** KeepTrack is a self-hosted library for anime, TV shows, films, books, YouTube videos and any other page. It shows cover art, the episode or page you are on, and the exact second where you stopped.

[![License](https://img.shields.io/badge/license-AGPLv3-blue?style=flat-square)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white)](go.mod)
[![React](https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react&logoColor=white)](frontend/package.json)
[![CI](https://github.com/4nonX/keeptrack/actions/workflows/ci.yml/badge.svg)](https://github.com/4nonX/keeptrack/actions/workflows/ci.yml)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/watch-dark.jpg">
  <img src="docs/screenshots/watch-light.jpg" alt="The Watch page: three shows that resume at the second where they stopped, a book on page 88, and titles saved for later">
</picture>

## What it does

- **Picks up where you stopped.** The browser extension saves the position when you pause, leave the page or close the tab. “Resume at 12:34” opens the page and jumps there.
- **Works across sites.** The same show on two sites is one item with a link to each. KeepTrack never needs your accounts on those sites.
- **Empties your tab bar.** The extension reads all your open tabs, recognises shows, films and videos, and saves and closes them in one go.
- **Looks titles up.** Cover art, descriptions, episode lists and air dates come from AniList, TVmaze, Cinemeta or TMDB, Open Library and YouTube.
- **Talks to other services.** AniList, MyAnimeList, Trakt and Simkl sync both ways. Letterboxd, Goodreads, StoryGraph and IMDb files can be imported. [More about services](docs/services.md)
- **Stays in step.** Every device shows changes at once, and Chrome on Android can install KeepTrack as an app.
- **Stays yours.** One small container and a PostgreSQL database on your own server, with a backup of the whole library as one file.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/library-dark.jpg">
  <img src="docs/screenshots/library-light.jpg" alt="The library: covers with progress bars, filters for status, tag and site, and tabs for each kind of title">
</picture>

<p>
  <img src="docs/screenshots/extension-tabs.jpg" alt="The extension lists the open tabs with the title and episode it found in each" width="67%">
  <img src="docs/screenshots/extension-popup.jpg" alt="The extension's window on an episode page, with title, type and episode filled in" width="32%">
</p>

<p>
  <img src="docs/screenshots/item.jpg" alt="The page of a book, with the page number, description, links, rating and notes" width="58%">
  <img src="docs/screenshots/phone-watch.jpg" alt="The Watch page on a phone" width="20%">
  <img src="docs/screenshots/phone-library.jpg" alt="The library on a phone" width="20%">
</p>

The screenshots show the running app with real titles. The covers were swapped for [artwork that may be shown here](docs/screenshots/credits.md); your library shows the original ones.

## Install

You need Docker with Compose.

```sh
git clone https://github.com/4nonX/keeptrack.git
cd keeptrack
cp .env.example .env      # then set POSTGRES_PASSWORD in .env
docker compose up -d --build
```

Open `http://<server>:8080` and create your account straight away. If port 8080 is taken, change `KEEPTRACK_PORT` in `.env`.

> [!IMPORTANT]
> Until the account exists, anyone who can reach the port can create it, and Compose opens the port on all of the server's network addresses. If others can reach the server, set `KEEPTRACK_PORT=127.0.0.1:8080` before the first start. Only the server itself can then open KeepTrack. From your own computer, run `ssh -L 8080:localhost:8080 <server>` and create the account at `http://localhost:8080`. Afterwards, keep that setting if your reverse proxy runs directly on the server, or change it back and run `docker compose up -d`.

[Releases](https://github.com/4nonX/keeptrack/releases) also come as an image. To use one instead of building it yourself, set `KEEPTRACK_IMAGE` in `.env`, then run `docker compose pull` and `docker compose up -d --no-build`.

> [!NOTE]
> Temporary, only while the image is private: sign in with `docker login ghcr.io` and a GitHub token that has the `read:packages` scope before you pull. A public image needs no sign-in.

To reach KeepTrack from outside your home, put it behind a reverse proxy with HTTPS or a VPN. The proxy has to pass on `X-Forwarded-Proto` and must not buffer `/api/v1/events`.

**Then connect your browser.** Settings has the extension, the steps and the connection code. It works in Chromium and Firefox based browsers and in Ladybird, and a bookmark covers the rest. [Browsers and phones](docs/browsers.md) says what each one needs.

## How progress is picked up

Your sites each have their own account, and most offer no way to read it from outside. KeepTrack therefore doesn't need those accounts. A browser extension reads the page you are on (title, season, episode) and the position of the video player, and reports that to your own server. It works the same on every site and never sees your passwords.

- The exact second is saved when you pause, leave the page or close the tab, and every 10 seconds in between.
- “Resume at 12:34” opens the page and jumps there. YouTube, Twitch, Vimeo and Netflix get their own start time links, which work on any device. On all other sites the extension moves the player, so the site has to be followed in the browser that opens the link. Without the extension, as in most phone browsers, the link opens the right page but the video doesn't jump. [What works on a phone](docs/browsers.md#on-a-phone)
- An episode counts as watched at 85% of its length. Its history entry still remembers where you stopped.
- Being on episode 7 marks 1 to 6 as watched. Going back to an old episode never lowers your progress.
- The same show on two sites is one item, with a link to each site.
- Each anime season is its own item, as on AniList. A TV show keeps all its seasons in one item.

## Make it yours

Settings, then Customize: light or dark, six palettes, your own accent color, fonts, text size, corners, cover size, covers or list, the default sort order, and which sections the Watch page shows in which order. All devices share the look, unless you keep a separate one on a device. Your own CSS can change the rest. If that CSS ever hides something you need, open `/customize?plain`.

The Sites page lists every website your titles come from. Each name opens the front page of that site, and the number next to it shows your titles there.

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
| `POSTGRES_PASSWORD` | none | Database password. Use only letters and digits: it becomes part of the database address as it is, where characters such as `@`, `/` or `%` stop KeepTrack from connecting |
| `KEEPTRACK_PORT` | `8080` | Port on the host |
| `KEEPTRACK_IMAGE` | `keeptrack:<version>`, built here | Uses a published image |
| `TMDB_API_KEY` | empty | Uses TMDB for films |
| `KEEPTRACK_ALLOW_PRIVATE_ADDRESSES` | `false` | Lets the server read pages on your own network |

## Good to know

- KeepTrack is made for one person: there is one account per server.
- Following a video needs the extension. The bookmark saves the page and the episode, but no position while you watch.
- The extension reads what a page shows. A site with an unusual layout may need to be taught once where its title and episode are.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) explains how to build, test and release KeepTrack. What changed in each version is in the [changelog](CHANGELOG.md). Please report security problems [privately](SECURITY.md).

## License

Copyright (C) 2026 4nonX. KeepTrack is free software under the [GNU Affero General Public License v3.0](LICENSE). You can use, self-host and change it freely. If you let others use a changed version over a network, you have to offer them its source code.

KeepTrack is not affiliated with any of the services named here. It uses the TMDB API and Trakt but is not endorsed or certified by TMDB or Trakt. The TMDB logo in `frontend/public/tmdb.svg` belongs to TMDB and is not covered by this license. Title details and covers belong to their owners and come from the services listed above.
