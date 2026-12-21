import type { Item, Kind, Status } from './types'

export const kindNames: Record<Kind, string> = { anime: 'Anime', tv: 'TV show', movie: 'Movie', video: 'Video', link: 'Bookmark' }
export const kindPlurals: Record<Kind, string> = { anime: 'Anime', tv: 'TV shows', movie: 'Movies', video: 'Videos', link: 'Bookmarks' }
export const kinds: Kind[] = ['anime', 'tv', 'movie', 'video', 'link']
export const statusNames: Record<Status, string> = {
  watching: 'Watching',
  planned: 'Planned',
  paused: 'Paused',
  completed: 'Completed',
  dropped: 'Dropped',
}
export const statuses: Status[] = ['watching', 'planned', 'paused', 'completed', 'dropped']

export const isEpisodic = (item: { kind: Kind }) => item.kind === 'anime' || item.kind === 'tv'

export function clock(seconds: number): string {
  const h = Math.floor(seconds / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  const s = String(Math.floor(seconds % 60)).padStart(2, '0')
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`
}

export function episodeLabel(item: { kind: Kind }, season: number, episode: number): string {
  return item.kind === 'tv' ? `Season ${season}, episode ${episode}` : `Episode ${episode}`
}

const relative = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' })
const weekday = new Intl.DateTimeFormat(undefined, { weekday: 'long', hour: 'numeric', minute: '2-digit' })
const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' })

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

/** True when everything that is out has been seen. */
export function caughtUp(item: Item): boolean {
  if (!isEpisodic(item) || unfinished(item)) return false
  if (item.air_status === 'upcoming') return true
  return item.air_status === 'airing' && item.aired_count > 0 && item.watched_count >= item.aired_count
}

export interface OpenTarget {
  url: string
  label: string
}

/** Where the main button leads: the next episode when its address is known, or the last page. */
export function openTarget(item: Item): OpenTarget | null {
  if (item.next_url && !caughtUp(item)) return { url: item.next_url, label: `Open episode ${item.link_episode + 1}` }
  if (!item.link_url) return null
  const current = unfinished(item)
  if (current && current.season === item.link_season && current.episode === item.link_episode)
    return { url: item.link_url, label: `${item.position_seconds > 0 ? 'Resume' : 'Open'} episode ${current.episode}` }
  if (!isEpisodic(item) && item.position_seconds > 0) return { url: item.link_url, label: 'Resume' }
  return { url: item.link_url, label: `Open ${item.link_site}` }
}
