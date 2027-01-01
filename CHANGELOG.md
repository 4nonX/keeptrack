# Changelog

What changed in each version of KeepTrack. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/).

## [2.3.0] - 2027-01-01

Update the server, then load the new extension from Settings in each browser. Don't remove the old one first, so that the browser stays connected: [how to update the extension](docs/browsers.md#update-the-extension). The database stays as it is.

### Added

- KeepTrack and its extension speak the language of the browser: Arabic, Chinese (simplified and traditional), Dutch, English, French, German, Italian, Japanese, Korean, Polish, Portuguese, Russian, Spanish and Turkish. Dates and numbers follow it, and Arabic runs from right to left. There is nothing to set.
- In any other language, KeepTrack stays in English and the translation that is built into browsers works on it. Before, it could break the page.

### Changed

- One design for every page and the extension: buttons, fields, tabs and the menu have the same height, lists are built the same way, and distances and text sizes come from one scale. On touch screens buttons, tabs and fields are larger.
- The pencil next to the groups looks like it belongs there, and stays in view on a phone, however many groups there are.
- On a phone, the filters stand in even pairs, and the menu fills the width.
- The text of the extension is as large in Vivaldi, Helium, Chrome, Edge and Brave as it already was in Firefox and Floorp.
- If you wrote CSS of your own: the colors and other variables listed under Settings, Customize are the same as before, but some names of classes changed.

### Fixed

- Closing a tab while a video plays saves the exact second, even if the browser drops the last message of the page. Firefox sometimes does, and the saved position was then up to a second old.

## [2.2.0] - 2026-12-31

Update the server, then load the new extension from Settings in each browser. Don't remove the old one first, so that the browser stays connected: [how to update the extension](docs/browsers.md#update-the-extension). The database stays as it is.

### Added

- The version that runs stands at the bottom of every page, and that of the extension at the bottom of its options.
- The extension connects with one click. “Connect” opens your KeepTrack, and “Allow” there finishes it, with no code to copy. A browser that lost its connection gets it back the same way and keeps its place in the list. Connection codes still work.
- The groups of the library and the Watch page can be edited, with the pencil next to them or under Settings, Customize. Rename them, put them in another order, combine types, such as anime and TV shows, remove groups, or add your own for everything with a certain tag. Types without a group are shown under “Other”.

### Changed

- The extension that you download from Settings holds the address of your server, so that “Connect” knows where to go.
- Every section of the Watch page is divided into the groups of the library, not only “Continue watching” and “Saved for later”.

### Fixed

- Weekdays, dates and times such as “2 minutes ago” no longer appear in the browser’s language in the middle of English sentences.
- A login to MyAnimeList or AniList that was started more than an hour ago is no longer offered again, only to be refused after you approve it. The form comes back with the reason, and Continue starts a new one.

## [2.1.0] - 2026-12-30

The first start adds a table to the database. Update the server, then load the new extension from Settings in each browser. Chromium based browsers load it from its own new folder, so don't unpack it over an old one: [how to update the extension](docs/browsers.md#update-the-extension).

### Added

- Pages of your own, for bookmarks or anything else. Settings, Pages makes, renames and deletes them, and puts all pages in the order you like. Fill one with “Add to this page”, or tick it on the page of a title. A page shows what is tagged with its name, so tags you already use can become pages.
- The Watch page has the tabs for each type, the search field and the filters of the library.

### Changed

- “Continue watching” and “Saved for later” are divided by type. “Saved for later” shows the newest six of each, and all of them once you pick a type or search.

### Fixed

- After an update of the extension, the copy from before no longer goes on looking for videos in open pages, where it logged an error every five seconds.
- The search field of the library no longer loses letters when you type quickly.
- Connecting MyAnimeList no longer ends on a bare error page there when your app has a different redirect address or the client ID is wrong. KeepTrack checks both before it sends you there, and says what to change. After a login with a wrong client secret, the form comes back with the reason.
- AniList’s client ID has to be a number, so a user name entered there is refused at once.
- An import says next to its button that it is running, how it ended, or what went wrong, and that stays until the next one. It used to appear at the top of the page, often out of sight. Restoring a backup, connecting a service and changing a cover do the same.
- Messages show on top of open dialogs instead of behind them.
- Notes, tags, pages, links, “Watched” on the Watch page and titles added by name or address are confirmed with a short message.
- The extension’s .zip now has a folder named after its version. Unpacking 2.0 over the folder of an older version made Chromium based browsers drop it at every start: [what to do](docs/browsers.md#update-the-extension).
- The extension’s options asked for a connection code even when the browser was connected, so it looked as if the connection got lost whenever a browser opened that page again. They now show the connection, and ask for a code only if there is none or the server no longer accepts it.

## [2.0.0] - 2026-12-28

The first start adds a column to the database. In Vivaldi, Helium, Chrome, Edge, Brave and Titanium this is the last update that needs a new connection and access to your sites again: [how to update the extension](docs/browsers.md#update-the-extension).

### Added

- “Copy code” in Settings shows and copies the connection code of a browser that is already set up, so that you can paste it into the extension again. Codes from before this version can be copied once their browser has reported to the updated server, which takes about a minute.

### Changed

- The server now keeps connection codes in readable form instead of only a hash, because it couldn't show them again otherwise. Whoever can read the database can use them. The backup from Settings doesn't contain them.

### Fixed

- A new version of the extension stays connected and keeps its settings in Chromium based browsers, whichever folder it is unpacked into. Before, the browser took every new folder for a different extension.

## [1.9.2] - 2026-12-28

The database and the extension don't change, so only the server needs the update.

### Changed

- A new password, set in Settings or with `reset-password`, now also disconnects the extension in every browser, so that a copied connection code stops working. Connect each browser again afterwards. What it saved in the meantime is kept and sent then.

### Fixed

- A `HEAD` request to `/api/v1/events` ends at once instead of holding its connection open.
- A device that was signed out or disconnected no longer hears about changes over a connection that was still open. It ends within half a minute.

## [1.9.1] - 2026-12-26

Update the server, then load the new extension from Settings in each browser. If KeepTrack is behind a reverse proxy, set `KEEPTRACK_TRUSTED_PROXIES`.

### Added

- `KEEPTRACK_TRUSTED_PROXIES` names your reverse proxies, so that failed logins are counted for each visitor. Without it, everyone behind the proxy shares one count, and somebody else's wrong passwords can lock you out.

### Fixed

- An episode number that a show doesn't have, such as a misread 99, no longer finishes the show or moves its progress. If the number is right after all, choose “Watched” in the extension's window.
- Progress that a browser kept while the server was away no longer replaces what you watched since.
- Many logins at once can no longer use up the server's memory.
- Servers that only deliver a cover are no longer told which page you watch the title on.
- “Save open tabs” and the extension's description say again what the extension does: it saves your place on every site you allow, and no longer has to be turned on for each one.

## [1.9.0] - 2026-12-24

**Before you update, use “Download backup” in Settings.** The first start changes the database, and older versions can't read it afterwards. Then load the new extension from Settings in each browser and choose “Allow all sites” once in its options.

### Added

- Your place in videos is saved from the start on every site KeepTrack may see, for titles in your library. You can turn off single sites or all of them. Before, every site had to be turned on by hand.
- The extension finds players that sites hide: in closed web components, in frames without an address of their own, and videos that are never put into the page.
- If a page doesn't say which episode is playing, the name in the browser's media controls is used.
- **Watching again:** every viewing has its own entry in the history. “Watch again” on a finished title starts it over and counts the round, and you can stop halfway without losing anything. AniList and MyAnimeList are told about it.
- History entries can be added for any day, and removed.
- **Specials and half episodes:** season 0 and numbers such as 12.5 are recognised, saved and resumed without moving your place in the regular episodes.
- **Versions of a film:** a director's cut or an extended edition is its own item, with its own progress and rating, next to the usual one. KeepTrack reads the version from the page, and you can also add one yourself.
- **Sites that number episodes differently:** if a site counts on through all seasons, KeepTrack finds the right season by itself. If a number is still wrong, correct it once in the extension's window. That title's later episodes on that site then follow, and the item page lists the correction so that you can remove it.

### Changed

- Trailers and clips no longer count for the film or show they belong to.
- After an update of the extension, pages that are already open are followed again without a reload.

### Fixed

- “Resume at” started at the beginning on sites that rewrite their address while they load, such as aniwave.
- A player that goes back to the start after the jump, or loads its video again, is brought back to the saved time.

## [1.8.2] - 2026-12-23

Update the server, then load the new extension from Settings in each browser and reload the pages you have open.

### Added

- If you open a “Resume at” link in a browser where KeepTrack doesn't follow the site or may not see its player, it asks for that first and then continues at the saved time. Before, the video silently started at the beginning.

### Fixed

- An episode that is already marked as watched offers “Resume at” when you watch it again and stop halfway. Before, the button only opened the page.

## [1.8.1] - 2026-12-23

Update the server, then load the new extension from Settings in each browser and reload the pages you have open.

### Added

- When KeepTrack may not see the player on a followed site, its toolbar button shows “!” and says what to allow. Before, it saved no time and gave no sign.
- “Save open tabs” shows the time it found for each tab, and asks for the access it needs to find it.

### Fixed

- Miruro: the episode is read from the address, on all of its domains.
- Players inside web components, as on Miruro, are found, so the browser can be asked for access to them.
- Pausing saves the exact second right away. Before, a video had to play for 30 seconds first.
- After you allow a player or all sites, open pages of followed sites start saving without a reload.

## [1.8.0] - 2026-12-23

**Before you update from 1.7.0 or older, use “Download backup” in Settings.** The first start of 1.8.0 changes the database, and older versions can't read it afterwards.

### Added

- Creating the first account needs a one-time setup code from the server's log, so that nobody else can do it first. Servers that already have an account don't change.
- Several people can share one server, each with their own login, library, connected services, browsers and look. The first account owns the server and adds or removes the others under Settings, People. Everything that is there already stays with the first account.
- Automatic checks for every change, and a release pipeline that publishes the image.
- `KEEPTRACK_IMAGE` runs a published image instead of building one.
- Documentation for browsers, connected services, contributing and security.
- The settings page shows the TMDB logo and the notice Trakt asks for, and titles in step with Simkl link to their page there.
- The settings page links to the source code and to the licenses of the software KeepTrack contains. The image carries them too.

### Fixed

- Books are read, not watched: the library's status filter, the Watch page and the extension's window now say so.
- Sending films or books to Letterboxd and Goodreads could open a tab that stayed blank.

## [1.7.0] - 2026-12-22

### Added

- The extension works in browsers on Android phones that can install extensions.
- A browser connects with one tap from the page that shows its connection code.
- Settings has steps for Titanium on Android, and for getting the extension signed so that Firefox keeps it.

### Changed

- Showing the extension where a site has its title or episode works by touch, with a button to stop.

## [1.6.0] - 2026-12-22

### Added

- New ratings, finished titles and plans go to Letterboxd and Goodreads through their own import pages.
- The extension's button shows how many changes wait to be sent there.
- The extension works in Floorp and Ladybird.

## [1.5.0] - 2026-12-22

### Added

- The Sites page lists every site with a link to its front page, and the library can be filtered by site.

### Fixed

- Short YouTube links count as YouTube.

## [1.4.0] - 2026-12-22

### Added

- AniList, MyAnimeList, Trakt and Simkl sync both ways. Letterboxd and Goodreads profiles are followed.
- Moviebase stays in step through Trakt.
- Files from Goodreads, StoryGraph, Letterboxd and IMDb can be imported, and files for the import pages of Letterboxd and Goodreads can be downloaded.
- Books, with the page you are on. Titles and covers come from Open Library.

## [1.3.0] - 2026-12-22

### Added

- The Customize page: brightness, palettes, accent color, fonts, text size, corners, cover size, list view, Watch page sections and your own CSS, shared by all devices or kept on one.

### Fixed

- In Firefox, the extension could send an old position after a newer one and bring back an earlier episode.

## [1.2.0] - 2026-12-21

### Added

- The exact second is saved when a video is paused, left or its tab is closed, with links that continue there. YouTube, Twitch, Vimeo and Netflix links work on any device; on other sites the extension moves the player.

## [1.1.0] - 2026-12-21

### Added

- The extension for Firefox based browsers, and a bookmark for all others.

### Fixed

- In Firefox, the extension changed server addresses to HTTPS and could not read pages.

## [1.0.0] - 2026-12-21

The first version.

### Added

- A library for anime, TV shows, films, YouTube videos and any other page, with status, rating, notes and tags.
- Cover art, descriptions and episodes from AniList, TVmaze, Cinemeta or TMDB, and YouTube.
- A browser extension that saves the open page, saves and closes all open tabs, and follows your progress on the sites you choose. If it reads a site wrong, you can show it where the title, season and episode are.
- The same title on several sites is one item with a link to each.
- Import from a list of links, a bookmarks file, an AniList profile or a MyAnimeList file.
- Every open device shows changes at once. Chrome on Android can install KeepTrack as an app and share pages to it.
- Backup of the whole library as one file, and restoring it.
- Setup with Docker Compose and PostgreSQL.
