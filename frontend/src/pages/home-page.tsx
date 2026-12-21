import { Check, ExternalLink } from 'lucide-react'
import { Link } from 'react-router'

import { api, messageOf } from '../api'
import { Cover } from '../components/cover'
import { Poster } from '../components/poster'
import { Ticks } from '../components/progress'
import { airs, caughtUp, clock, episodeLabel, isEpisodic, openTarget, unfinished } from '../format'
import { useAction, useItems, useTitle } from '../hooks'
import type { Item } from '../types'

export function HomePage() {
  useTitle('')
  const items = useItems()
  if (items.isPending) return null
  if (items.isError) return <p className="problem">{messageOf(items.error)}</p>
  if (items.data.length === 0) return <Welcome />

  const active = items.data.filter((i) => i.status === 'watching')
  const ready = active.filter((i) => !caughtUp(i))
  const waiting = active.filter(caughtUp).sort((a, b) => (a.next_airs_at ?? '9').localeCompare(b.next_airs_at ?? '9'))
  const planned = items.data.filter((i) => i.status === 'planned').sort((a, b) => b.created_at.localeCompare(a.created_at))
  return (
    <>
      <section>
        <h1>Continue watching</h1>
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
      {waiting.length > 0 && (
        <section>
          <h2>Waiting for new episodes</h2>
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
      )}
      {planned.length > 0 && (
        <section>
          <header className="section-head">
            <h2>Saved for later</h2>
            {planned.length > 12 && <Link to="/library?status=planned">All {planned.length}</Link>}
          </header>
          <div className="grid">
            {planned.slice(0, 12).map((item) => (
              <Poster key={item.id} item={item} />
            ))}
          </div>
        </section>
      )}
    </>
  )
}

function ResumeCard({ item }: { item: Item }) {
  const advance = useAction({ run: () => api<Item>('POST', `/items/${item.id}/advance`, { delta: 1 }) })
  const target = openTarget(item)
  const current = unfinished(item)
  const episode = current ?? { season: item.next_season, episode: item.next_episode }
  const named = !current || (current.season === item.next_season && current.episode === item.next_episode)
  return (
    <li className="resume">
      <Link to={`/item/${item.id}`} aria-hidden tabIndex={-1}>
        <Cover item={item} />
      </Link>
      <div className="resume-body">
        <h3>
          <Link to={`/item/${item.id}`}>{item.title}</Link>
        </h3>
        {isEpisodic(item) && episode.episode > 0 && (
          <p>
            {episodeLabel(item, episode.season, episode.episode)}
            {named && item.next_episode_name && <span className="muted"> {item.next_episode_name}</span>}
          </p>
        )}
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
            <Check aria-hidden /> {isEpisodic(item) ? `Watched ${item.next_episode || ''}`.trim() : 'Watched'}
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
          <Link to="/settings#extension">Connect your browser</Link> with the extension. It saves all open tabs at once and follows your progress on any site you choose.
        </li>
        <li>
          Or <Link to="/import">paste a list of links</Link>, a bookmarks file, or a list from AniList or MyAnimeList.
        </li>
        <li>
          Or <Link to="/add">add one title</Link> by name or address.
        </li>
      </ol>
    </section>
  )
}
