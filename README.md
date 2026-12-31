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
- **Works for a household.** Several people can share one server, each with their own login, library, connected services and browsers.
- **Speaks your language.** KeepTrack and its extension follow the language of the browser, in 14 languages from Arabic to Turkish. For any other, the translation built into the browser works on its pages.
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

If port 8080 is taken, change `KEEPTRACK_PORT` in `.env`. Then open `http://<server>:8080` and create your account, which owns the server. That needs a one-time setup code, so that nobody else who finds the page can do it first. The server writes the code to its log:

```sh
docker compose logs app
```

Look for `code=` near the end. Every start makes a new code, so use the newest one. Once that account exists, no code works any more.

[Releases](https://github.com/4nonX/keeptrack/releases) also come as an image. To use one instead of building it yourself, set `KEEPTRACK_IMAGE` in `.env`, then run `docker compose pull` and `docker compose up -d --no-build`.

To reach KeepTrack from outside your home, put it behind a reverse proxy with HTTPS or a VPN. The proxy has to pass on `X-Forwarded-Proto` and must not buffer `/api/v1/events`. Name its address in `KEEPTRACK_TRUSTED_PROXIES`, or ten wrong passwords from anybody lock you out for five minutes, because all visitors look like the proxy.

**Then connect your browser.** Settings has the extension and the steps, and one click connects it. It works in Chromium and Firefox based browsers and in Ladybird, and a bookmark covers the rest. [Browsers and phones](docs/browsers.md) says what each one needs.

## How progress is picked up

Your sites each have their own account, and most offer no way to read it from outside. KeepTrack therefore doesn't need those accounts. A browser extension reads the page you are on (title, season, episode) and the position of the video player, and reports that to your own server. It works the same on every site and never sees your passwords.

- The exact second is saved when you pause, leave the page or close the tab, and every 10 seconds in between.
- “Resume at 12:34” opens the page and jumps there. YouTube, Twitch, Vimeo and Netflix get their own start time links, which work on any device. On all other sites the extension moves the player, so it needs access to the site in the browser that opens the link. Without the extension, as in most phone browsers, the link opens the right page but the video doesn't jump. [What works on a phone](docs/browsers.md#on-a-phone)
- An episode counts as watched at 85% of its length. Its history entry still remembers where you stopped.
- If you watch an episode or film again, that gets a history entry of its own. “Watch again” starts a finished title over and counts how often you finished it.
- Being on episode 7 marks 1 to 6 as watched. Going back to an old episode never lowers your progress. An episode number that the show doesn't have is kept in the history, but doesn't move your progress.
- The same show on two sites is one item, with a link to each site.
- Each anime season is its own item, as on AniList. A TV show keeps all its seasons in one item.
- Some sites count on through all seasons. KeepTrack compares that with the number of episodes in each season: episode 26 of an anime whose first season has 25 becomes episode 1 of the next one. Where that is not enough, correct the number once in the extension's window, and it applies to the later episodes of that title on that site.
- Specials (season 0) and half episodes such as 12.5 are kept in the history and can be resumed. They don't move your place in the regular episodes.
- A director's cut or another version of a film is its own item next to the usual one.

## Make it yours

Settings, then Customize: light or dark, six palettes, your own accent color, fonts, text size, corners, cover size, covers or list, the default sort order, and which sections the Watch page shows in which order. All devices share the look, unless you keep a separate one on a device. Your own CSS can change the rest. If that CSS ever hides something you need, open `/customize?plain`.

The library and the Watch page are divided into the same groups, one for each type at first. The pencil next to them lets you rename, reorder, combine and remove groups, and add your own for everything with a certain tag.

KeepTrack is not only for things to watch. Settings, Pages makes pages with names of your own, such as “Recipes” or “Read at work”, and puts all pages in the order you like. A page shows everything tagged with its name.

## Share it with others

The account you create first owns the server. Under Settings, People, the owner adds others with a user name and a first password, and can remove them again, which deletes their library. There is no open sign-up.

Everyone has a library, connected services, browsers, taught sites and a look of their own, and nobody sees those of the others, not even the owner. Whoever runs the server can still read its database, as with any self-hosted app. A look that is kept on one device applies to everyone who uses that browser.

## Find your sites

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

- **Back up:** Settings has “Download backup”. The file holds the whole library of the person who is signed in, and can also be restored into the library of somebody else.
- **Update:** see in the [changelog](CHANGELOG.md) what to do first, such as a backup. Then:
  1. Replace the files, with `git pull` if you cloned them.
  2. Run `docker compose up -d --build`. If you use a published image, write the new version into `KEEPTRACK_IMAGE` in `.env` instead, then run `docker compose pull` and `docker compose up -d --no-build`. The database is migrated on start.
  3. If the extension changed, load the new one from Settings in each browser, over the old one. It doesn't update by itself. [What to look out for](docs/browsers.md#update-the-extension)
- **Forgot the password:** `docker compose exec app /keeptrack reset-password`. If several people use the server, add the user name at the end. As with a password changed in Settings, connect the extension again afterwards in each browser.
- **Logs:** `docker compose logs app`

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `POSTGRES_PASSWORD` | none | Database password. Use only letters and digits: it becomes part of the database address as it is, where characters such as `@`, `/` or `%` stop KeepTrack from connecting |
| `KEEPTRACK_PORT` | `8080` | Port on the host |
| `KEEPTRACK_IMAGE` | `keeptrack:<version>`, built here | Uses a published image |
| `TMDB_API_KEY` | empty | Uses TMDB for films |
| `KEEPTRACK_ALLOW_PRIVATE_ADDRESSES` | `false` | Lets the server read pages on your own network |
| `KEEPTRACK_TRUSTED_PROXIES` | empty | Addresses or networks of your reverse proxies, separated by commas, as KeepTrack sees them. `X-Forwarded-For` is believed only from these |

## Good to know

- Following a video needs the extension. The bookmark saves the page and the episode, but no position while you watch.
- The extension reads what a page shows. A site with an unusual layout may need to be taught once where its title and episode are.
- Connected services know less than KeepTrack. Specials, half episodes and single history entries stay here. Watching again reaches AniList and MyAnimeList, while Trakt and Simkl keep the first time. Of several versions of a film, only the usual one is sent, or the oldest if you don't have that one.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) explains how to build, test and release KeepTrack. What changed in each version is in the [changelog](CHANGELOG.md). Please report security problems [privately](SECURITY.md).

## License

Copyright (C) 2026 4nonX. KeepTrack is free software under the [GNU Affero General Public License v3.0](LICENSE). You can use, self-host and change it freely. If you let others use a changed version over a network, you have to offer them its source code.

KeepTrack is not affiliated with any of the services named here. It uses the TMDB API and Trakt but is not endorsed or certified by TMDB or Trakt. The TMDB logo in `frontend/public/tmdb.svg` belongs to TMDB and is not covered by this license. Title details and covers belong to their owners and come from the services listed above.
