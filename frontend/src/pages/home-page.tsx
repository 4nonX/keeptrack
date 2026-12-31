import { Check, ExternalLink } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'

import { api, messageOf } from '../api'
import { Cover } from '../components/cover'
import { FilterBar } from '../components/filter-bar'
import { Entries } from '../components/poster'
import { progressText, Ticks } from '../components/progress'
import { Words } from '../components/words'
import { filtered, useFilters, type Filters } from '../filters'
import { airs, caughtUp, clock, episodeLabel, isEpisodic, nameOf, openTarget, stoppedIn } from '../format'
import { grouped, groupName } from '../groups'
import { useAction, useItems, useTitle } from '../hooks'
import { t } from '../language'
import { sectionNames, useLook } from '../look'
import { sorts } from '../sorts'
import type { Group, Item } from '../types'

export function HomePage() {
  useTitle('')
  const items = useItems()
  const { look } = useLook()
  const { filters, set } = useFilters()
  if (items.isPending) return null
  if (items.isError) return <p className="problem">{messageOf(items.error)}</p>
  if (items.data.length === 0) return <Welcome />

  // Only what this page can show counts, so that no tab leads to an empty page.
  const parts = look.home.flatMap((name) => sections[name] ?? [])
  const all = items.data.filter((i) => parts.some((s) => s.has(i)))
  const here = { ...filters, status: '' }
  const found = filtered(all, here, look.groups)
  const filtering = [here.kind, here.tag, here.site, here.query.trim()].some(Boolean)
  return (
    <div className="home">
      <h1 className="visually-hidden">{t('Watch')}</h1>
      {(all.length > 0 || filtering) && <FilterBar items={all} filters={here} set={set} usualSort="" noStatus />}
      {filtering && found.length === 0 ? (
        <p className="muted">{t('Nothing on this page matches these filters.')}</p>
      ) : (
        look.home.map((section) => <Section key={section} name={section} items={found} filters={here} filtering={filtering} />)
      )}
      {look.home.length === 0 && (
        <p className="muted">
          <Words text="This page has no sections. Turn some on under <0>Customize</0>." tags={[<Link to="/customize" />]} />
        </p>
      )}
    </div>
  )
}

type Compare = (a: Item, b: Item) => number
const newest: Compare = (a, b) => b.created_at.localeCompare(a.created_at)
const lastFinished: Compare = (a, b) => (b.completed_at ?? '').localeCompare(a.completed_at ?? '')
const nextAired: Compare = (a, b) => (a.next_airs_at ?? '9').localeCompare(b.next_airs_at ?? '9')

/** What each section holds and in which order, and where the library shows the same titles. */
const sections: Record<string, { has: (item: Item) => boolean; order?: Compare; library: string }> = {
  continue: { has: (i) => i.status === 'watching' && !caughtUp(i), library: 'status=watching' },
  waiting: { has: (i) => i.status === 'watching' && caughtUp(i), order: nextAired, library: 'status=watching' },
  planned: { has: (i) => i.status === 'planned', order: newest, library: 'status=planned' },
  favorites: { has: (i) => i.favorite, library: 'status=favorite' },
  added: { has: () => true, order: newest, library: 'sort=added' },
  paused: { has: (i) => i.status === 'paused', library: 'status=paused' },
  completed: { has: (i) => i.status === 'completed', order: lastFinished, library: 'status=completed' },
}
const shelfLength = 12
/** How many titles of each group show until the person looks for something. */
const groupLength = 6

function Section({ name, items, filters, filtering }: { name: string; items: Item[]; filters: Filters; filtering: boolean }) {
  const { look } = useLook()
  const section = sections[name]
  if (!section) return null
  const found = items.filter(section.has)
  const order = sorts[filters.sort]?.compare ?? section.order
  if (order) found.sort(order)
  if (name === 'continue') return <Continue items={found} divided={!filters.kind} filtering={filtering} />
  if (found.length === 0) return null

  const show = (some: Item[]) => (name === 'waiting' ? <Waiting items={some} /> : <Entries items={some} />)
  const inLibrary = (kind: string) => {
    const params = new URLSearchParams(section.library)
    for (const [key, value] of Object.entries({ kind, tag: filters.tag, site: filters.site, q: filters.query })) if (value) params.set(key, value)
    return `/library?${params}`
  }
  // What is planned or waiting can be seen here in full, the rest only starts here.
  const complete = name === 'waiting' || (name === 'planned' && (filtering || Boolean(filters.kind)))
  if (filters.kind)
    return (
      <section>
        <header className="section-head">
          <h2>{sectionNames[name]}</h2>
          {!complete && found.length > shelfLength && <Link to={inLibrary(filters.kind)}>{t('All {n}', { n: found.length })}</Link>}
        </header>
        {show(complete ? found : found.slice(0, shelfLength))}
      </section>
    )
  return (
    <section>
      <h2>{sectionNames[name]}</h2>
      {grouped(found, look.groups).map(({ group, items: its }) => (
        <GroupPart key={group.id} group={group} count={its.length} all={!complete && its.length > groupLength ? inLibrary(group.id) : ''}>
          {show(complete ? its : its.slice(0, groupLength))}
        </GroupPart>
      ))}
    </section>
  )
}

/** The titles of one group within a section. */
function GroupPart({ group, count, all = '', children }: { group: Group; count: number; all?: string; children: ReactNode }) {
  return (
    <div className="kind-group">
      <header className="section-head">
        <h3>
          {groupName(group)} <span className="nums">{count}</span>
        </h3>
        {all && (
          <Link to={all} aria-label={t('All {n} {name}', { n: count, name: groupName(group) })}>
            {t('All {n}', { n: count })}
          </Link>
        )}
      </header>
      {children}
    </div>
  )
}

function Continue({ items, divided, filtering }: { items: Item[]; divided: boolean; filtering: boolean }) {
  const { groups } = useLook().look
  if (items.length === 0 && filtering) return null
  const books = items.some((i) => i.kind === 'book')
  const others = items.some((i) => i.kind !== 'book')
  const cards = (some: Item[]) => (
    <ul className="resume-list">
      {some.map((item) => (
        <ResumeCard key={item.id} item={item} />
      ))}
    </ul>
  )
  return (
    <section>
      <h2>{!books ? sectionNames.continue : others ? t('Continue watching and reading') : t('Continue reading')}</h2>
      {items.length === 0 ? (
        <p className="muted">
          <Words text="Nothing is in progress. Pick something from <0>what you planned</0>, or <1>add a title</1>." tags={[<Link to="/library?status=planned" />, <Link to="/add" />]} />
        </p>
      ) : divided ? (
        grouped(items, groups).map(({ group, items: its }) => (
          <GroupPart key={group.id} group={group} count={its.length}>
            {cards(its)}
          </GroupPart>
        ))
      ) : (
        cards(items)
      )}
    </section>
  )
}

function Waiting({ items }: { items: Item[] }) {
  return (
    <ul className="waiting">
      {items.map((item) => (
        <li key={item.id}>
          <Link to={`/item/${item.id}`}>
            <Cover item={item} />
            <span>
              <strong>{item.title}</strong>
              <span className="muted">
                {item.next_airs_at ? t('Episode {episode} airs {when}', { episode: item.next_air_episode || item.next_episode, when: airs(item.next_airs_at) }) : t('No date announced yet')}
              </span>
            </span>
          </Link>
        </li>
      ))}
    </ul>
  )
}

function ResumeCard({ item }: { item: Item }) {
  const advance = useAction({ run: () => api<Item>('POST', `/items/${item.id}/advance`, { delta: 1 }), done: t('Saved {name}', { name: nameOf(item) }) })
  const target = openTarget(item)
  const current = stoppedIn(item)
  const episode = current ?? { season: item.next_season, episode: item.next_episode }
  const named = !current || (current.season === item.next_season && current.episode === item.next_episode)
  return (
    <li className="resume">
      <Link to={`/item/${item.id}`} aria-hidden tabIndex={-1}>
        <Cover item={item} />
      </Link>
      <div className="resume-body">
        <h4>
          <Link to={`/item/${item.id}`}>{nameOf(item)}</Link>
        </h4>
        {isEpisodic(item) && episode.episode > 0 && (
          <p>
            {episodeLabel(item, episode.season, episode.episode)}
            {named && item.next_episode_name && <span className="muted"> {item.next_episode_name}</span>}
          </p>
        )}
        {item.kind === 'book' && <p className="muted">{[item.original_title, progressText(item)].filter(Boolean).join(', ')}</p>}
        {(current !== null || !isEpisodic(item)) && item.duration_seconds > 0 && item.position_seconds > 0 && (
          <p className="muted nums">
            {t('{time} of {length}', { time: clock(item.position_seconds), length: clock(item.duration_seconds) })}
          </p>
        )}
        <Ticks item={item} />
        <div className="resume-actions">
          {target ? (
            <a className="button button-main" href={target.url} target="_blank" rel="noreferrer">
              <ExternalLink aria-hidden /> {target.label}
            </a>
          ) : (
            <Link className="button" to={`/item/${item.id}`}>
              {t('Add a link')}
            </Link>
          )}
          <button type="button" className="button" disabled={advance.isPending} onClick={() => advance.mutate()}>
            <Check aria-hidden /> {isEpisodic(item) && item.next_episode ? t('Watched {episode}', { episode: item.next_episode }) : item.kind === 'book' ? t('Read') : t('Watched')}
          </button>
        </div>
      </div>
    </li>
  )
}

function Welcome() {
  return (
    <section className="welcome">
      <h1>{t('Your library is empty')}</h1>
      <p>{t('Start with the tabs you have open right now, then close them.')}</p>
      <ol>
        <li>
          <Words
            text="<0>Connect your browser</0> with the extension. It saves all open tabs at once and saves your place in the shows and films in your library, on every site you allow."
            tags={[<Link to="/settings#extension" />]}
          />
        </li>
        <li>
          <Words text="Or <0>paste a list of links</0>, a bookmarks file, or an export from Goodreads, Letterboxd, IMDb or MyAnimeList." tags={[<Link to="/import" />]} />
        </li>
        <li>
          <Words text="Or <0>connect the services you use</0>, so that they stay in step." tags={[<Link to="/connections" />]} />
        </li>
        <li>
          <Words text="Or <0>add one title</0> by name or address." tags={[<Link to="/add" />]} />
        </li>
      </ol>
    </section>
  )
}
