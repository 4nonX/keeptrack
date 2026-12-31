import type { Item, Kind, Status } from './types'

export const kindNames: Record<Kind, string> = { anime: 'Anime', tv: 'TV show', movie: 'Movie', book: 'Book', video: 'Video', link: 'Bookmark' }
export const kindPlurals: Record<Kind, string> = { anime: 'Anime', tv: 'TV shows', movie: 'Movies', book: 'Books', video: 'Videos', link: 'Bookmarks' }
export const kinds: Kind[] = ['anime', 'tv', 'movie', 'book', 'video', 'link']
export const statusNames: Record<Status, string> = {
  watching: 'Watching',
  planned: 'Planned',
  paused: 'Paused',
  completed: 'Completed',
  dropped: 'Dropped',
}
export const statuses: Status[] = ['watching', 'planned', 'paused', 'completed', 'dropped']

const bookStatusNames: Record<Status, string> = {
  watching: 'Reading',
  planned: 'Want to read',
  paused: 'Paused',
  completed: 'Read',
  dropped: 'Did not finish',
}

/** A status in the words that fit the type: books are read, not watched. */
export const statusName = (item: { kind: Kind }, status: Status) => (item.kind === 'book' ? bookStatusNames : statusNames)[status]

/** A status for a list of titles, which may hold books, other types or both. */
export function listStatusName(items: { kind: Kind }[], status: Status): string {
  const books = items.some((i) => i.kind === 'book')
  const others = items.some((i) => i.kind !== 'book')
  if (books && others && status === 'watching') return 'Watching or reading'
  return (books && !others ? bookStatusNames : statusNames)[status]
}

export const isEpisodic = (item: { kind: Kind }) => item.kind === 'anime' || item.kind === 'tv'

export function clock(seconds: number): string {
  const h = Math.floor(seconds / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  const s = String(Math.floor(seconds % 60)).padStart(2, '0')
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`
}

/** The title together with its version, which tells two cuts of a film apart. */
export const nameOf = (item: { title: string; version: string }) => (item.version ? `${item.title} (${item.version})` : item.title)

const ordinal = new Intl.PluralRules('en', { type: 'ordinal' })
const endings: Partial<Record<Intl.LDMLPluralRule, string>> = { one: 'st', two: 'nd', few: 'rd' }

/** 1st, 2nd, 3rd and so on. */
export const nth = (n: number) => `${n}${endings[ordinal.select(n)] ?? 'th'}`

export function episodeLabel(item: { kind: Kind }, season: number, episode: number): string {
  if (season === 0) return `Special ${episode}`
  return item.kind === 'tv' ? `Season ${season}, episode ${episode}` : `Episode ${episode}`
}

// The app speaks English, so its dates do too, whatever language the browser has.
const language = navigator.language.startsWith('en') ? navigator.language : 'en-GB'
const relative = new Intl.RelativeTimeFormat(language, { numeric: 'auto' })
const weekday = new Intl.DateTimeFormat(language, { weekday: 'long', hour: 'numeric', minute: '2-digit' })
const date = new Intl.DateTimeFormat(language, { dateStyle: 'medium' })

export function ago(iso: string): string {
  const minutes = (new Date(iso).getTime() - Date.now()) / 60000
  if (Math.abs(minutes) < 60) return relative.format(Math.round(minutes), 'minute')
  if (Math.abs(minutes) < 60 * 24) return relative.format(Math.round(minutes / 60), 'hour')
  if (Math.abs(minutes) < 60 * 24 * 14) return relative.format(Math.round(minutes / 1440), 'day')
  return date.format(new Date(iso))
}

export function airs(iso: string): string {
  const at = new Date(iso)
  const days = (at.getTime() - Date.now()) / 86400000
  return days < 6 ? weekday.format(at) : date.format(at)
}

export const onDate = (iso: string) => date.format(new Date(iso))

/** The episode that is open but not finished, if there is one. */
export function unfinished(item: Item): { season: number; episode: number } | null {
  const ahead =
    item.current_season > item.progress_season ||
    (item.current_season === item.progress_season && item.current_episode > item.progress_episode)
  return item.current_episode > 0 && ahead ? { season: item.current_season, episode: item.current_episode } : null
}

/** The episode that a video was stopped in: an unfinished one, or a watched one that was started again. */
export function stoppedIn(item: Item): { season: number; episode: number } | null {
  if (item.resume_url && item.current_episode > 0) return { season: item.current_season, episode: item.current_episode }
  return unfinished(item)
}

/** True when everything that is out has been seen. */
export function caughtUp(item: Item): boolean {
  if (!isEpisodic(item) || stoppedIn(item)) return false
  if (item.air_status === 'upcoming') return true
  return item.air_status === 'airing' && item.aired_count > 0 && item.watched_count >= item.aired_count
}

export interface OpenTarget {
  url: string
  label: string
}

/** Where the main button leads: the place where a video was stopped, the next episode when its address is known, or the last page. */
export function openTarget(item: Item): OpenTarget | null {
  if (item.resume_url) return { url: item.resume_url, label: `Resume at ${clock(item.position_seconds)}` }
  if (item.next_url && !caughtUp(item)) return { url: item.next_url, label: `Open episode ${item.link_episode + 1}` }
  if (!item.link_url) return null
  const current = unfinished(item)
  if (current && current.season === item.link_season && current.episode === item.link_episode) return { url: item.link_url, label: `Open episode ${current.episode}` }
  return { url: item.link_url, label: `Open ${item.link_site}` }
}
