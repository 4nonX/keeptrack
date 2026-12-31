export type Kind = 'anime' | 'tv' | 'movie' | 'book' | 'video' | 'link'
export type Status = 'planned' | 'watching' | 'paused' | 'completed' | 'dropped'

export interface Item {
  id: string
  kind: Kind
  title: string
  original_title: string
  /** The cut of a film, such as "Director's Cut". Empty for the usual one. */
  version: string
  status: Status
  favorite: boolean
  rating: number | null
  notes: string
  tags: string[]
  genres: string[]
  description: string
  year: number
  score: number
  cover: string
  banner: string
  provider: string
  provider_id: string
  provider_url: string
  air_status: '' | 'upcoming' | 'airing' | 'ended'
  runtime_minutes: number
  total_episodes: number
  next_airs_at: string | null
  next_air_episode: number
  progress_season: number
  progress_episode: number
  current_season: number
  current_episode: number
  position_seconds: number
  duration_seconds: number
  meta_state: 'pending' | 'matched' | 'unmatched' | 'none'
  meta_error: string
  created_at: string
  last_watched_at: string | null
  completed_at: string | null
  /** How often it was finished again after the first time. */
  rewatches: number
  /** True while a title that was finished before is being watched again. */
  rewatching: boolean
  watched_count: number
  aired_count: number
  next_season: number
  next_episode: number
  next_episode_name: string
  link_url: string
  link_site: string
  /** Every site the title has a page on, latest first. */
  sites: string[]
  link_season: number
  link_episode: number
  next_url: string
  resume_url: string
}

export interface Link {
  id: string
  site: string
  url: string
  page_title: string
  season: number
  episode: number
  visited_at: string
}

/** One viewing. Season 0 holds the specials, and an episode can be a half one such as 12.5. */
export interface Watch {
  id: string
  /** 2 when it was the second time, and so on. */
  times: number
  season: number
  episode: number
  site: string
  position_seconds: number
  duration_seconds: number
  finished: boolean
  last_at: string
  resume_url: string
}

/** How a site counts episodes, learnt from a correction. */
export interface Numbering {
  id: string
  site: string
  /** As the site says it, 0 when it doesn't. */
  season: number
  from: number
  to_season: number
  shift: number
}

export interface Episode {
  season: number
  number: number
  name: string
  airs_at: string | null
}

export interface Detail extends Item {
  links: Link[] | null
  history: Watch[] | null
  episodes: Episode[] | null
  numbering: Numbering[] | null
  /** Its page on Simkl, when it is in step with Simkl. */
  simkl_url: string
}

export interface SearchHit {
  provider: string
  id: string
  kind: Kind
  title: string
  original_title: string
  year: number
  cover: string
  total_episodes: number
  known_id: string
}

export interface ImportEntry {
  url: string
  page_title: string
  detection: { title: string; season: number; episode: number; special: boolean; kind: Kind; site: string }
  known: Item | null
}

export interface ImportSummary {
  source: string
  added: number
  updated: number
  skipped: number
}

export interface Token {
  id: string
  name: string
  created_at: string
  last_used_at: string | null
}

export interface Connection {
  service: string
  state: 'pending' | 'active' | 'expired'
  account: string
  push: boolean
  client_id: string
  open_url: string
  user_code: string
  last_sync_at: string | null
  last_error: string
  received: number
  sent: number
  busy: boolean
}

/** A website with pages in the library. */
export interface Site {
  site: string
  url: string
  titles: number
  visited_at: string
}

/** Changes that a site takes only as a file on its import page. */
export interface Handoff {
  service: string
  list: 'films' | 'watchlist' | 'books'
  url: string
  titles: number
  last_sent: number
  last_at: string | null
}

export interface SiteRule {
  site: string
  title_selector: string
  season_selector: string
  episode_selector: string
}

export interface ServerStatus {
  setup_required: boolean
  signed_in: boolean
  version: string
  /** Who is signed in. */
  person?: string
  username?: string
  /** True for the person who may add and remove people. */
  owner?: boolean
}

/** Somebody with a login and a library on this server. */
export interface Person {
  id: string
  username: string
  owner: boolean
  created_at: string
}

/** An entry of the menu. Only pages that the person made have a name. */
export interface Page {
  id: string
  name?: string
}

/** What the library and the Watch page are divided into. */
export interface Group {
  id: string
  name: string
  /** The types that belong to it. */
  kinds: Kind[]
  /** Whatever has this tag belongs to it, whatever its type. */
  tag: string
}

export interface Look {
  mode: string
  palette: string
  accent: string
  corners: string
  font: string
  text: string
  covers: string
  captions: string
  view: string
  sort: string
  home: string[]
  groups: Group[]
  css: string
}
