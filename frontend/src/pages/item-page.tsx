import { Check, ChevronLeft, ChevronRight, ExternalLink, Heart, Minus, Plus, Trash2 } from 'lucide-react'
import { useState, type FormEvent, type ReactNode } from 'react'
import { useNavigate, useParams } from 'react-router'

import { ApiError, api, messageOf } from '../api'
import { Cover } from '../components/cover'
import { Dialog } from '../components/dialog'
import { progressText, Ticks } from '../components/progress'
import { TitleSearch } from '../components/title-search'
import { ago, airs, clock, episodeLabel, isEpisodic, kindNames, kinds, onDate, openTarget, statuses, statusName } from '../format'
import { useAction, useItem, useItems, useTitle } from '../hooks'
import type { Detail, Episode, Item, Kind, Status } from '../types'

type Patch = Partial<Pick<Item, 'title' | 'kind' | 'status' | 'favorite' | 'notes' | 'tags' | 'total_episodes' | 'progress_season' | 'progress_episode'>> & { rating?: number }
type Panel = '' | 'match' | 'cover' | 'merge' | 'delete' | 'edit'

export function ItemPage() {
  const { id = '' } = useParams()
  const item = useItem(id)
  useTitle(item.data?.title ?? '')
  if (item.isPending) return null
  if (item.isError)
    return <p className="problem">{item.error instanceof ApiError && item.error.status === 404 ? 'This item is no longer in your library.' : messageOf(item.error)}</p>
  return <ItemView key={item.data.id} item={item.data} />
}

function ItemView({ item }: { item: Detail }) {
  const navigate = useNavigate()
  const [panel, setPanel] = useState<Panel>('')
  const close = () => setPanel('')
  const update = useAction({ run: (patch: Patch) => api<Item>('PATCH', `/items/${item.id}`, patch) })
  const advance = useAction({ run: (delta: 1 | -1) => api<Item>('POST', `/items/${item.id}/advance`, { delta }) })
  const refresh = useAction({ run: () => api<Item>('POST', `/items/${item.id}/refresh`), done: 'Looking it up again' })
  const target = openTarget(item)
  const facts = [
    kindNames[item.kind],
    item.year || '',
    item.kind === 'book' && item.total_episodes ? `${item.total_episodes} pages` : '',
    item.runtime_minutes ? `${item.runtime_minutes} min` : '',
    item.score ? `rated ${(item.score / 10).toFixed(1)}` : '',
  ].filter(Boolean)
  const links = item.links ?? []
  const history = item.history ?? []
  const episodes = item.episodes ?? []

  return (
    <article className="item">
      {item.banner && (
        <div className="banner" aria-hidden>
          <img src={`/covers/${item.banner}`} alt="" />
        </div>
      )}
      <div className="item-top">
        <Cover item={item} className="item-cover" />
        <header className="item-head">
          <h1>{item.title}</h1>
          {item.original_title && item.original_title !== item.title && <p className="muted">{item.kind === 'book' ? `by ${item.original_title}` : item.original_title}</p>}
          <p>{facts.join(', ')}</p>
          {item.genres.length > 0 && <p className="muted">{item.genres.join(', ')}</p>}
          <div className="item-actions">
            {target && (
              <a className="button button-main" href={target.url} target="_blank" rel="noreferrer">
                <ExternalLink aria-hidden /> {target.label}
              </a>
            )}
            <select aria-label="Status" value={item.status} onChange={(e) => update.mutate({ status: e.target.value as Status })}>
              {statuses.map((s) => (
                <option key={s} value={s}>
                  {statusName(item, s)}
                </option>
              ))}
            </select>
            <button
              type="button"
              className="icon-button"
              aria-pressed={item.favorite}
              aria-label="Favorite"
              onClick={() => update.mutate({ favorite: !item.favorite })}
            >
              <Heart aria-hidden />
            </button>
          </div>
        </header>
      </div>

      {item.meta_state === 'pending' && (
        <p className="notice">
          {item.meta_error ? `The title database did not answer, so this will be retried. Reason: ${item.meta_error}.` : 'Looking up cover art and details…'}
        </p>
      )}
      {item.meta_state === 'unmatched' && (
        <p className="notice">
          No database entry matched this title.{' '}
          <button type="button" className="link" onClick={() => setPanel('match')}>
            Find it yourself
          </button>
        </p>
      )}

      <div className="item-columns">
        <div>
          {isEpisodic(item) && (
            <section>
              <h2>Progress</h2>
              <div className="stepper">
                <button type="button" className="icon-button" aria-label="One episode back" disabled={advance.isPending || item.watched_count === 0} onClick={() => advance.mutate(-1)}>
                  <Minus aria-hidden />
                </button>
                <strong className="nums">{progressText(item) || 'Not started'}</strong>
                <button type="button" className="icon-button" aria-label="One episode forward" disabled={advance.isPending || item.next_episode === 0} onClick={() => advance.mutate(1)}>
                  <Plus aria-hidden />
                </button>
              </div>
              <Ticks item={item} />
              {item.next_airs_at && (
                <p className="muted">
                  {item.next_air_episode ? `Episode ${item.next_air_episode}` : 'The next episode'} airs {airs(item.next_airs_at)}
                </p>
              )}
              {episodes.length > 0 && <Episodes item={item} episodes={episodes} onPick={(season, episode) => update.mutate({ progress_season: season, progress_episode: episode })} />}
            </section>
          )}
          {item.kind === 'book' && <Pages item={item} save={(page) => update.mutate({ progress_episode: page })} />}
          {!isEpisodic(item) && item.duration_seconds > 0 && (
            <section>
              <h2>Progress</h2>
              <p className="nums">
                {clock(item.position_seconds)} of {clock(item.duration_seconds)}
              </p>
              <Ticks item={item} />
            </section>
          )}
          {(item.description || item.simkl_url) && (
            <section>
              <h2>About</h2>
              {item.description && <p className="description">{item.description}</p>}
              {item.description && item.provider_url && item.provider !== 'youtube' && (
                <p>
                  <a href={item.provider_url} target="_blank" rel="noreferrer">
                    More on {{ anilist: 'AniList', tvmaze: 'TVmaze', cinemeta: 'IMDb', tmdb: 'TMDB', openlibrary: 'Open Library' }[item.provider] ?? item.provider}
                  </a>
                </p>
              )}
              {item.simkl_url && (
                <p>
                  <a href={item.simkl_url} target="_blank" rel="noreferrer">
                    More on Simkl
                  </a>
                </p>
              )}
            </section>
          )}
          {history.length > 0 && (
            <section>
              <h2>History</h2>
              <ul className="history">
                {history.slice(0, 30).map((w) => (
                  <li key={`${w.season}/${w.episode}`}>
                    <span>
                      {w.episode > 0 ? episodeLabel(item, w.season, w.episode) : item.title}
                      {!w.finished && w.duration_seconds > 0 && <span className="muted nums"> stopped at {clock(w.position_seconds)}</span>}
                    </span>
                    {w.resume_url && (
                      <a className="nums" href={w.resume_url} target="_blank" rel="noreferrer">
                        Resume at {clock(w.position_seconds)}
                      </a>
                    )}
                    <span className="muted">
                      {w.site && `${w.site}, `}
                      {ago(w.last_at)}
                    </span>
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>

        <aside>
          <Links item={item} links={links} />
          <section>
            <h2 id="rating-label">Your rating</h2>
            <div className="rating" role="group" aria-labelledby="rating-label">
              {Array.from({ length: 10 }, (_, i) => i + 1).map((n) => (
                <button key={n} type="button" aria-pressed={(item.rating ?? 0) >= n} aria-label={`${n} of 10`} onClick={() => update.mutate({ rating: item.rating === n ? 0 : n })}>
                  {n}
                </button>
              ))}
            </div>
          </section>
          <Notes item={item} save={(patch) => update.mutate(patch)} />
          <section>
            <h2>Manage</h2>
            <div className="stack">
              <button type="button" className="button" onClick={() => setPanel('edit')}>
                Edit title and type
              </button>
              {item.kind !== 'link' && item.kind !== 'video' && (
                <button type="button" className="button" onClick={() => setPanel('match')}>
                  {item.kind === 'book' ? 'Wrong book? Match again' : 'Wrong show? Match again'}
                </button>
              )}
              <button type="button" className="button" onClick={() => setPanel('cover')}>
                Change cover
              </button>
              <button type="button" className="button" onClick={() => setPanel('merge')}>
                Merge with another item
              </button>
              <button type="button" className="button" disabled={refresh.isPending} onClick={() => refresh.mutate()}>
                Refresh details
              </button>
              <button type="button" className="button button-danger" onClick={() => setPanel('delete')}>
                <Trash2 aria-hidden /> Delete
              </button>
            </div>
          </section>
        </aside>
      </div>

      {panel === 'edit' && <EditDialog item={item} onClose={close} save={(patch) => update.mutate(patch, { onSuccess: close })} />}
      {panel === 'match' && <MatchDialog item={item} onClose={close} onDone={(id) => (id === item.id ? close() : void navigate(`/item/${id}`, { replace: true }))} />}
      {panel === 'cover' && <CoverDialog item={item} onClose={close} />}
      {panel === 'merge' && <MergeDialog item={item} onClose={close} onDone={(id) => void navigate(`/item/${id}`, { replace: true })} />}
      {panel === 'delete' && <DeleteDialog item={item} onClose={close} onDone={() => void navigate('/library', { replace: true })} />}
    </article>
  )
}

function Pages({ item, save }: { item: Item; save: (page: number) => void }) {
  return (
    <section>
      <h2>Progress</h2>
      <form
        className="stepper"
        key={item.progress_episode}
        onSubmit={(e) => {
          e.preventDefault()
          save(Number(new FormData(e.currentTarget).get('page')))
        }}
      >
        <label htmlFor="page">On page</label>
        <input id="page" name="page" type="number" className="page-number" min={0} max={item.total_episodes || 10000} defaultValue={item.progress_episode} />
        {item.total_episodes > 0 && <span className="muted">of {item.total_episodes}</span>}
        <button type="submit" className="button">
          Save
        </button>
      </form>
      <Ticks item={item} />
    </section>
  )
}

function Episodes({ item, episodes, onPick }: { item: Item; episodes: Episode[]; onPick: (season: number, episode: number) => void }) {
  const seasons = [...new Set(episodes.map((e) => e.season))]
  const [season, setSeason] = useState(() => (seasons.includes(item.next_season) ? item.next_season : (seasons.at(-1) ?? 1)))
  const index = seasons.indexOf(season)
  const isSeen = (e: Episode) => e.season < item.progress_season || (e.season === item.progress_season && e.number <= item.progress_episode)
  const step = (by: number, label: string, icon: ReactNode) => (
    <button type="button" className="icon-button" aria-label={label} disabled={seasons[index + by] === undefined} onClick={() => setSeason(seasons[index + by] ?? season)}>
      {icon}
    </button>
  )
  return (
    <>
      <div className="season-head">
        {step(-1, 'Previous season', <ChevronLeft aria-hidden />)}
        <h3>Season {season}</h3>
        {step(1, 'Next season', <ChevronRight aria-hidden />)}
      </div>
      <ol className="episodes">
        {episodes
          .filter((e) => e.season === season)
          .map((e) => {
            const seen = isSeen(e)
            const future = e.airs_at !== null && new Date(e.airs_at) > new Date()
            return (
              <li key={e.number} className={seen ? 'seen' : future ? 'unaired' : ''}>
                <button
                  type="button"
                  aria-pressed={seen}
                  title={seen ? 'Mark this and later episodes as not watched' : 'Mark as watched up to here'}
                  onClick={() => onPick(e.season, seen ? e.number - 1 : e.number)}
                >
                  <span className="nums">{e.number}</span>
                  <span>{e.name}</span>
                  {seen ? <Check aria-hidden /> : <span className="muted">{e.airs_at ? onDate(e.airs_at) : ''}</span>}
                </button>
              </li>
            )
          })}
      </ol>
    </>
  )
}

function Links({ item, links }: { item: Detail; links: NonNullable<Detail['links']> }) {
  const [url, setUrl] = useState('')
  const add = useAction({ run: () => api('POST', `/items/${item.id}/links`, { url }), onDone: () => setUrl('') })
  const remove = useAction({ run: (link: string) => api('DELETE', `/items/${item.id}/links/${link}`) })
  return (
    <section>
      <h2>{item.kind === 'book' ? 'Links' : 'Where you watch it'}</h2>
      <ul className="links">
        {links.map((link) => (
          <li key={link.id}>
            <a href={link.url} target="_blank" rel="noreferrer" title={link.page_title || link.url}>
              {link.site}
            </a>
            <span className="muted">
              {link.episode > 0 && `ep. ${link.episode}, `}
              {ago(link.visited_at)}
            </span>
            <button type="button" className="icon-button" aria-label={`Remove ${link.site}`} onClick={() => remove.mutate(link.id)}>
              <Minus aria-hidden />
            </button>
          </li>
        ))}
      </ul>
      <form
        className="joined"
        onSubmit={(e) => {
          e.preventDefault()
          add.mutate()
        }}
      >
        <input type="url" required placeholder="https://" aria-label="Address of a page" value={url} onChange={(e) => setUrl(e.target.value)} />
        <button type="submit" className="button" disabled={add.isPending}>
          Add
        </button>
      </form>
    </section>
  )
}

function Notes({ item, save }: { item: Item; save: (patch: Patch) => void }) {
  return (
    <section>
      <h2>Notes and tags</h2>
      <label className="visually-hidden" htmlFor="notes">
        Notes
      </label>
      <textarea id="notes" rows={4} placeholder="Notes" defaultValue={item.notes} key={`n${item.notes}`} onBlur={(e) => e.target.value !== item.notes && save({ notes: e.target.value })} />
      <label className="visually-hidden" htmlFor="tags">
        Tags, separated by commas
      </label>
      <input
        id="tags"
        placeholder="Tags, separated by commas"
        defaultValue={item.tags.join(', ')}
        key={`t${item.tags.join()}`}
        onBlur={(e) => e.target.value !== item.tags.join(', ') && save({ tags: e.target.value.split(',') })}
      />
    </section>
  )
}

function EditDialog({ item, onClose, save }: { item: Item; onClose: () => void; save: (patch: Patch) => void }) {
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const patch: Patch = { title: String(form.get('title')) }
    const kind = String(form.get('kind')) as Kind
    if (kind !== item.kind) patch.kind = kind
    if (form.has('total')) patch.total_episodes = Number(form.get('total'))
    if (form.has('episode')) {
      const season = Number(form.get('season') ?? item.progress_season)
      const episode = Number(form.get('episode'))
      if (season !== item.progress_season || episode !== item.progress_episode) {
        patch.progress_season = season
        patch.progress_episode = episode
      }
    }
    save(patch)
  }
  return (
    <Dialog title="Edit title and type" onClose={onClose}>
      <form className="fields" onSubmit={submit}>
        <label>
          Title
          <input name="title" defaultValue={item.title} required />
        </label>
        <label>
          Type
          <select name="kind" defaultValue={item.kind}>
            {kinds.map((k) => (
              <option key={k} value={k}>
                {kindNames[k]}
              </option>
            ))}
          </select>
        </label>
        {item.kind === 'book' && (
          <label>
            Pages in your edition, 0 if unknown
            <input name="total" type="number" min={0} max={10000} defaultValue={item.total_episodes} />
          </label>
        )}
        {isEpisodic(item) && (
          <>
            {item.kind === 'tv' && (
              <label>
                Watched up to season
                <input name="season" type="number" min={1} max={200} defaultValue={item.progress_season} />
              </label>
            )}
            <label>
              Watched up to episode
              <input name="episode" type="number" min={0} max={10000} defaultValue={item.progress_episode} />
            </label>
            {item.meta_state !== 'matched' && (
              <label>
                Episodes in total, 0 if unknown
                <input name="total" type="number" min={0} max={10000} defaultValue={item.total_episodes} />
              </label>
            )}
          </>
        )}
        <button type="submit" className="button button-main">
          Save
        </button>
      </form>
    </Dialog>
  )
}

function MatchDialog({ item, onClose, onDone }: { item: Item; onClose: () => void; onDone: (id: string) => void }) {
  const [text, setText] = useState(item.title)
  const [query, setQuery] = useState(item.title)
  const match = useAction({
    run: (hit: { provider: string; id: string }) => api<Item>('POST', `/items/${item.id}/match`, hit),
    onDone: (result) => onDone(result.id),
    done: 'Matched',
  })
  return (
    <Dialog title="Which title is it?" onClose={onClose}>
      <form
        className="joined"
        onSubmit={(e) => {
          e.preventDefault()
          setQuery(text.trim())
        }}
      >
        <input aria-label="Title" value={text} onChange={(e) => setText(e.target.value)} />
        <button type="submit" className="button">
          Search
        </button>
      </form>
      <TitleSearch
        query={query}
        action={(hit) => (
          <button type="button" className="button" disabled={match.isPending} onClick={() => match.mutate({ provider: hit.provider, id: hit.id })}>
            {hit.known_id && hit.known_id !== item.id ? 'Merge into this' : 'This one'}
          </button>
        )}
      />
    </Dialog>
  )
}

function CoverDialog({ item, onClose }: { item: Item; onClose: () => void }) {
  const [url, setUrl] = useState('')
  const set = useAction({
    run: (source: File | string) => api<Item>('POST', `/items/${item.id}/cover`, typeof source === 'string' ? { url: source } : source),
    onDone: onClose,
    done: 'Cover changed',
  })
  return (
    <Dialog title="Change cover" onClose={onClose}>
      <div className="fields">
        <label>
          Image file
          <input
            type="file"
            accept="image/jpeg,image/png,image/webp,image/gif,image/avif"
            onChange={(e) => {
              const file = e.target.files?.[0]
              if (file) set.mutate(file)
            }}
          />
        </label>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            set.mutate(url)
          }}
        >
          <label htmlFor="cover-url">Or the address of an image</label>
          <div className="joined">
            <input id="cover-url" type="url" required placeholder="https://" value={url} onChange={(e) => setUrl(e.target.value)} />
            <button type="submit" className="button" disabled={set.isPending}>
              Use it
            </button>
          </div>
        </form>
      </div>
    </Dialog>
  )
}

function MergeDialog({ item, onClose, onDone }: { item: Item; onClose: () => void; onDone: (id: string) => void }) {
  const items = useItems()
  const [filter, setFilter] = useState('')
  const merge = useAction({ run: (into: string) => api<Item>('POST', `/items/${item.id}/merge`, { into }), onDone: (result) => onDone(result.id), done: 'Merged' })
  const words = filter.toLowerCase()
  const others = (items.data ?? []).filter((i) => i.id !== item.id && i.title.toLowerCase().includes(words)).slice(0, 30)
  return (
    <Dialog title="Merge with another item" onClose={onClose}>
      <p>The links, history and furthest progress of “{item.title}” move to the item you choose. This can’t be undone.</p>
      <input type="search" aria-label="Filter" placeholder="Filter by title" value={filter} onChange={(e) => setFilter(e.target.value)} />
      <ul className="hits">
        {others.map((o) => (
          <li key={o.id}>
            <span className="hit-text">
              <strong>{o.title}</strong>
              <span className="muted">{kindNames[o.kind]}</span>
            </span>
            <button type="button" className="button" disabled={merge.isPending} onClick={() => merge.mutate(o.id)}>
              Merge into this
            </button>
          </li>
        ))}
      </ul>
    </Dialog>
  )
}

function DeleteDialog({ item, onClose, onDone }: { item: Item; onClose: () => void; onDone: () => void }) {
  const remove = useAction({ run: () => api('DELETE', `/items/${item.id}`), onDone, done: 'Deleted' })
  return (
    <Dialog title={`Delete “${item.title}”?`} onClose={onClose}>
      <p>Its progress, history, notes and links go with it. This can’t be undone.</p>
      <div className="dialog-actions">
        <button type="button" className="button" onClick={onClose}>
          Keep it
        </button>
        <button type="button" className="button button-danger" disabled={remove.isPending} onClick={() => remove.mutate()}>
          Delete
        </button>
      </div>
    </Dialog>
  )
}
