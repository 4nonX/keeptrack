import { Check, ExternalLink } from 'lucide-react'
import { Link } from 'react-router'

import { api, messageOf } from '../api'
import { Cover } from '../components/cover'
import { Entries } from '../components/poster'
import { progressText, Ticks } from '../components/progress'
import { airs, caughtUp, clock, episodeLabel, isEpisodic, nameOf, openTarget, stoppedIn } from '../format'
import { useAction, useItems, useTitle } from '../hooks'
import { sectionNames, useLook } from '../look'
import type { Item } from '../types'

export function HomePage() {
  useTitle('')
  const items = useItems()
  const { look } = useLook()
  if (items.isPending) return null
  if (items.isError) return <p className="problem">{messageOf(items.error)}</p>
  if (items.data.length === 0) return <Welcome />

  return (
    <div className="home">
      <h1 className="visually-hidden">Watch</h1>
      {look.home.map((section) => (
        <Section key={section} name={section} items={items.data} />
      ))}
      {look.home.length === 0 && (
        <p className="muted">
          This page has no sections. Turn some on under <Link to="/customize">Customize</Link>.
        </p>
      )}
    </div>
  )
}

const newest = (a: Item, b: Item) => b.created_at.localeCompare(a.created_at)
const lastFinished = (a: Item, b: Item) => (b.completed_at ?? '').localeCompare(a.completed_at ?? '')

/** The sections that show plain entries, and where the rest of them are. */
const shelves: Record<string, { pick: (items: Item[]) => Item[]; all: string }> = {
  planned: { pick: (items) => items.filter((i) => i.status === 'planned').sort(newest), all: '/library?status=planned' },
  favorites: { pick: (items) => items.filter((i) => i.favorite), all: '/library?status=favorite' },
  added: { pick: (items) => [...items].sort(newest), all: '/library?sort=added' },
  paused: { pick: (items) => items.filter((i) => i.status === 'paused'), all: '/library?status=paused' },
  completed: { pick: (items) => items.filter((i) => i.status === 'completed').sort(lastFinished), all: '/library?status=completed' },
}
const shelfLength = 12

function Section({ name, items }: { name: string; items: Item[] }) {
  if (name === 'continue') return <Continue items={items} />
  if (name === 'waiting') return <Waiting items={items} />
  const shelf = shelves[name]
  const found = shelf?.pick(items) ?? []
  if (!shelf || found.length === 0) return null
  return (
    <section>
      <header className="section-head">
        <h2>{sectionNames[name]}</h2>
        {found.length > shelfLength && <Link to={shelf.all}>All {found.length}</Link>}
      </header>
      <Entries items={found.slice(0, shelfLength)} />
    </section>
  )
}

function Continue({ items }: { items: Item[] }) {
  const ready = items.filter((i) => i.status === 'watching' && !caughtUp(i))
  const books = ready.some((i) => i.kind === 'book')
  const others = ready.some((i) => i.kind !== 'book')
  return (
    <section>
      <h2>{!books ? sectionNames.continue : others ? 'Continue watching and reading' : 'Continue reading'}</h2>
      {ready.length === 0 ? (
        <p className="muted">
          Nothing is in progress. Pick something from <Link to="/library?status=planned">what you planned</Link>, or <Link to="/add">add a title</Link>.
        </p>
      ) : (
        <ul className="resume-list">
          {ready.map((item) => (
            <ResumeCard key={item.id} item={item} />
          ))}
        </ul>
      )}
    </section>
  )
}

function Waiting({ items }: { items: Item[] }) {
  const waiting = items.filter((i) => i.status === 'watching' && caughtUp(i)).sort((a, b) => (a.next_airs_at ?? '9').localeCompare(b.next_airs_at ?? '9'))
  if (waiting.length === 0) return null
  return (
    <section>
      <h2>{sectionNames.waiting}</h2>
      <ul className="waiting">
        {waiting.map((item) => (
          <li key={item.id}>
            <Link to={`/item/${item.id}`}>
              <Cover item={item} />
              <span>
                <strong>{item.title}</strong>
                <span className="muted">
                  {item.next_airs_at ? `Episode ${item.next_air_episode || item.next_episode} airs ${airs(item.next_airs_at)}` : 'No date announced yet'}
                </span>
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}

function ResumeCard({ item }: { item: Item }) {
  const advance = useAction({ run: () => api<Item>('POST', `/items/${item.id}/advance`, { delta: 1 }), done: `Saved ${nameOf(item)}` })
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
        <h3>
          <Link to={`/item/${item.id}`}>{nameOf(item)}</Link>
        </h3>
        {isEpisodic(item) && episode.episode > 0 && (
          <p>
            {episodeLabel(item, episode.season, episode.episode)}
            {named && item.next_episode_name && <span className="muted"> {item.next_episode_name}</span>}
          </p>
        )}
        {item.kind === 'book' && <p className="muted">{[item.original_title, progressText(item)].filter(Boolean).join(', ')}</p>}
        {(current !== null || !isEpisodic(item)) && item.duration_seconds > 0 && item.position_seconds > 0 && (
          <p className="muted nums">
            {clock(item.position_seconds)} of {clock(item.duration_seconds)}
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
              Add a link
            </Link>
          )}
          <button type="button" className="button" disabled={advance.isPending} onClick={() => advance.mutate()}>
            <Check aria-hidden /> {isEpisodic(item) ? `Watched ${item.next_episode || ''}`.trim() : item.kind === 'book' ? 'Read' : 'Watched'}
          </button>
        </div>
      </div>
    </li>
  )
}

function Welcome() {
  return (
    <section className="welcome">
      <h1>Your library is empty</h1>
      <p>Start with the tabs you have open right now, then close them.</p>
      <ol>
        <li>
          <Link to="/settings#extension">Connect your browser</Link> with the extension. It saves all open tabs at once and saves your place in the shows and films in your library, on every site you allow.
        </li>
        <li>
          Or <Link to="/import">paste a list of links</Link>, a bookmarks file, or an export from Goodreads, Letterboxd, IMDb or MyAnimeList.
        </li>
        <li>
          Or <Link to="/connections">connect the services you use</Link>, so that they stay in step.
        </li>
        <li>
          Or <Link to="/add">add one title</Link> by name or address.
        </li>
      </ol>
    </section>
  )
}
