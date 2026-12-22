# Bring in and connect other services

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
