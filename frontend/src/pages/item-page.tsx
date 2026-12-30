import { useQueryClient } from '@tanstack/react-query'
import { Check, ChevronLeft, ChevronRight, ExternalLink, Heart, Minus, Plus, RotateCcw, Trash2 } from 'lucide-react'
import { useState, type FormEvent, type ReactNode } from 'react'
import { Link, useNavigate, useParams } from 'react-router'

import { ApiError, api, messageOf } from '../api'
import { Cover } from '../components/cover'
import { Dialog } from '../components/dialog'
import { Outcome } from '../components/outcome'
import { progressText, Ticks } from '../components/progress'
import { TitleSearch } from '../components/title-search'
import { ago, airs, clock, episodeLabel, isEpisodic, kindNames, kinds, nameOf, nth, onDate, openTarget, statuses, statusName } from '../format'
import { useAction, useItem, useItems, usePages, useTitle } from '../hooks'
import { isOn, tagsWith } from '../menu'
import type { Detail, Episode, Item, Kind, Numbering, Page, Status, Watch } from '../types'

type Patch = Partial<Pick<Item, 'title' | 'version' | 'kind' | 'status' | 'favorite' | 'notes' | 'tags' | 'total_episodes' | 'progress_season' | 'progress_episode'>> & { rating?: number }
type Panel = '' | 'match' | 'cover' | 'merge' | 'delete' | 'edit' | 'viewing' | 'version'

export function ItemPage() {
  const { id = '' } = useParams()
  const item = useItem(id)
  useTitle(item.data ? nameOf(item.data) : '')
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
  const edit = useAction({ run: (patch: Patch) => api<Item>('PATCH', `/items/${item.id}`, patch), done: 'Saved' })
  const advance = useAction({ run: (delta: 1 | -1) => api<Item>('POST', `/items/${item.id}/advance`, { delta }) })
  const refresh = useAction({ run: () => api<Item>('POST', `/items/${item.id}/refresh`), done: 'Looking it up again' })
  const rewatch = useAction({ run: (start: boolean) => api<Item>(start ? 'POST' : 'DELETE', `/items/${item.id}/rewatch`) })
  const library = useItems()
  const cuts = item.kind === 'movie' && item.provider ? (library.data ?? []).filter((i) => i.id !== item.id && i.provider === item.provider && i.provider_id === item.provider_id) : []
  const target = openTarget(item)
  const again = item.kind === 'book' ? 'Read again' : 'Watch again'
  const facts = [
    kindNames[item.kind],
    item.year || '',
    item.kind === 'book' && item.total_episodes ? `${item.total_episodes} pages` : '',
    item.runtime_minutes ? `${item.runtime_minutes} min` : '',
    item.score ? `rated ${(item.score / 10).toFixed(1)}` : '',
    item.rewatches > 0 ? `${item.kind === 'book' ? 'read' : 'watched'} ${item.rewatches + 1} times` : '',
  ].filter(Boolean)
  const links = item.links ?? []
  const history = item.history ?? []
  const episodes = item.episodes ?? []
  const numbering = item.numbering ?? []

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
          <h1>
            {item.title}
            {item.version && <span className="version"> {item.version}</span>}
          </h1>
          {item.original_title && item.original_title !== item.title && <p className="muted">{item.kind === 'book' ? `by ${item.original_title}` : item.original_title}</p>}
          <p>{facts.join(', ')}</p>
          {item.genres.length > 0 && <p className="muted">{item.genres.join(', ')}</p>}
          {cuts.length > 0 && (
            <p>
              Other versions:{' '}
              {cuts.map((cut, i) => (
                <span key={cut.id}>
                  {i > 0 && ', '}
                  <Link to={`/item/${cut.id}`}>{cut.version || 'Usual version'}</Link>
                </span>
              ))}
            </p>
          )}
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
            {item.status === 'completed' && item.kind !== 'link' && (
              <button type="button" className="button" disabled={rewatch.isPending} onClick={() => rewatch.mutate(true)}>
                <RotateCcw aria-hidden /> {again}
              </button>
            )}
          </div>
        </header>
      </div>

      {item.rewatching && (
        <p className="notice">
          You are {item.kind === 'book' ? 'reading' : 'watching'} this for the {nth(item.rewatches + 2)} time. What you {item.kind === 'book' ? 'read' : 'watched'} before is still in the history.{' '}
          <button type="button" className="link" disabled={rewatch.isPending} onClick={() => rewatch.mutate(false)}>
            Stop, and mark it as completed again
          </button>
        </p>
      )}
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
          {item.kind === 'book' && <Pages item={item} save={(page) => edit.mutate({ progress_episode: page })} />}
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
          {item.kind !== 'link' && <History item={item} history={history} onAdd={() => setPanel('viewing')} />}
        </div>

        <aside>
          <Links item={item} links={links} />
          {numbering.length > 0 && <Counting item={item} rules={numbering} />}
          <OnPages item={item} />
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
          <Notes item={item} save={(patch) => edit.mutate(patch)} />
          <section>
            <h2>Manage</h2>
            <div className="stack">
              <button type="button" className="button" onClick={() => setPanel('edit')}>
                Edit title and type
              </button>
              {item.kind === 'movie' && item.provider && (
                <button type="button" className="button" onClick={() => setPanel('version')}>
                  Add another version
                </button>
              )}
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

      {panel === 'edit' && <EditDialog item={item} onClose={close} busy={edit.isPending} save={(patch) => edit.mutate(patch, { onSuccess: close })} />}
      {panel === 'viewing' && <ViewingDialog item={item} onClose={close} />}
      {panel === 'version' && <VersionDialog item={item} onClose={close} onDone={(id) => void navigate(`/item/${id}`)} />}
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
  const add = useAction({ run: () => api('POST', `/items/${item.id}/links`, { url }), onDone: () => setUrl(''), done: 'Link added' })
  const remove = useAction({ run: (link: string) => api('DELETE', `/items/${item.id}/links/${link}`), done: 'Link removed' })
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
              {link.episode > 0 && (link.season === 0 ? `special ${link.episode}, ` : `ep. ${link.episode}, `)}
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

function History({ item, history, onAdd }: { item: Item; history: Watch[]; onAdd: () => void }) {
  const [all, setAll] = useState(false)
  const remove = useAction({ run: (w: Watch) => api<Item>('DELETE', `/items/${item.id}/history/${w.id}`), done: 'Removed from the history' })
  const name = (w: Watch) => {
    if (w.episode > 0) return episodeLabel(item, w.season, w.episode)
    return isEpisodic(item) ? 'Finished' : item.title
  }
  const shown = all ? history : history.slice(0, 30)
  return (
    <section>
      <header className="section-head">
        <h2>History</h2>
        <button type="button" className="link" onClick={onAdd}>
          Add an entry
        </button>
      </header>
      {history.length === 0 && <p className="muted">{item.kind === 'book' ? 'No days are noted yet.' : 'Nothing has been watched yet.'}</p>}
      <ul className="history">
        {shown.map((w) => (
          <li key={w.id}>
            <span>
              {name(w)}
              {w.times > 1 && <span className="muted">, {nth(w.times)} time</span>}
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
            <button type="button" className="icon-button" aria-label={`Remove ${name(w)} from the history`} disabled={remove.isPending} onClick={() => remove.mutate(w)}>
              <Minus aria-hidden />
            </button>
          </li>
        ))}
      </ul>
      {shown.length < history.length && (
        <button type="button" className="button" onClick={() => setAll(true)}>
          Show all {history.length}
        </button>
      )}
    </section>
  )
}

/** What was learnt about the numbers of a site, in words. */
function counting(item: Item, rule: Numbering): string {
  const seen = rule.season > 1 ? `Season ${rule.season}, episode ${rule.from}` : `Episode ${rule.from}`
  if (rule.shift === 0 && Math.max(rule.season, 1) === rule.to_season) return 'The site’s own numbers are right'
  return `${seen} there is ${episodeLabel(item, rule.to_season, rule.from + rule.shift).toLowerCase()} here, and so on`
}

/** The corrections that KeepTrack applies to the episode numbers of a site. */
function Counting({ item, rules }: { item: Item; rules: Numbering[] }) {
  const forget = useAction({ run: (rule: Numbering) => api('DELETE', `/items/${item.id}/numbering/${rule.id}`), done: 'Forgotten' })
  return (
    <section>
      <h2>Episode numbers</h2>
      <p className="muted">Learnt from your corrections.</p>
      <ul className="history">
        {rules.map((rule) => (
          <li key={rule.id}>
            <span>
              {rule.site}
              <span className="muted counting">{counting(item, rule)}</span>
            </span>
            <button type="button" className="icon-button" aria-label={`Forget the correction for ${rule.site}`} disabled={forget.isPending} onClick={() => forget.mutate(rule)}>
              <Minus aria-hidden />
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
}

function ViewingDialog({ item, onClose }: { item: Item; onClose: () => void }) {
  const today = new Date()
  const day = [today.getFullYear(), String(today.getMonth() + 1).padStart(2, '0'), String(today.getDate()).padStart(2, '0')].join('-')
  const add = useAction({
    run: (viewing: { season: number; episode: number; at: string }) => api<Item>('POST', `/items/${item.id}/history`, viewing),
    onDone: onClose,
    done: 'Added to the history',
  })
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const chosen = String(form.get('day'))
    add.mutate({
      season: item.kind === 'tv' ? Number(form.get('season')) : form.has('special') ? 0 : 1,
      episode: Number(form.get('episode') ?? 0),
      at: (chosen === day ? new Date() : new Date(`${chosen}T12:00`)).toISOString(),
    })
  }
  return (
    <Dialog title="Add to the history" onClose={onClose}>
      <form className="fields" onSubmit={submit}>
        {item.kind === 'tv' && (
          <label>
            Season, 0 for specials
            <input name="season" type="number" min={0} max={200} required defaultValue={item.next_season || item.progress_season} />
          </label>
        )}
        {isEpisodic(item) && (
          <label>
            Episode
            <input name="episode" type="number" min={0.1} max={10000} step="any" required defaultValue={item.next_episode || ''} />
          </label>
        )}
        {item.kind === 'anime' && (
          <label className="check">
            <input name="special" type="checkbox" /> It is a special
          </label>
        )}
        <label>
          Day
          <input name="day" type="date" min="1900-01-01" max={day} required defaultValue={day} />
        </label>
        <button type="submit" className="button button-main" disabled={add.isPending}>
          Add
        </button>
      </form>
    </Dialog>
  )
}

function VersionDialog({ item, onClose, onDone }: { item: Item; onClose: () => void; onDone: (id: string) => void }) {
  const add = useAction({ run: (version: string) => api<Item>('POST', `/items/${item.id}/versions`, { version }), onDone: (added) => onDone(added.id), done: 'Version added' })
  return (
    <Dialog title="Add another version" onClose={onClose}>
      <form
        className="fields"
        onSubmit={(e) => {
          e.preventDefault()
          add.mutate(String(new FormData(e.currentTarget).get('version')))
        }}
      >
        <p>It gets its own progress, rating and history, next to {item.version ? `the ${item.version} version` : 'this one'}.</p>
        <label>
          Version
          <input name="version" required maxLength={100} placeholder="Director’s Cut" />
        </label>
        <button type="submit" className="button button-main" disabled={add.isPending}>
          Add
        </button>
      </form>
    </Dialog>
  )
}

/** The pages of the person's own that the item is on. */
function OnPages({ item }: { item: Detail }) {
  const client = useQueryClient()
  const pages = usePages()
  const own = (pages.data ?? []).filter((p) => p.name)
  const put = useAction({
    run: ({ page, on }: { page: Page; on: boolean }) => api<Item>('PATCH', `/items/${item.id}`, { tags: tagsWith(item, page, on) }),
    // The next tick has to start from these tags.
    onDone: ({ tags }) => client.setQueryData<Detail>(['item', item.id], (old) => old && { ...old, tags }),
  })
  if (own.length === 0) return null
  const checked = (page: Page) => (put.isPending && put.variables.page.id === page.id ? put.variables.on : isOn(item, page))
  return (
    <section>
      <h2>On your pages</h2>
      <div className="stack">
        {own.map((page) => (
          <label key={page.id} className="check">
            <input type="checkbox" checked={checked(page)} disabled={put.isPending} onChange={(e) => put.mutate({ page, on: e.target.checked })} />
            {page.name}
          </label>
        ))}
      </div>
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

function EditDialog({ item, busy, onClose, save }: { item: Item; busy: boolean; onClose: () => void; save: (patch: Patch) => void }) {
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const patch: Patch = { title: String(form.get('title')) }
    const kind = String(form.get('kind')) as Kind
    if (kind !== item.kind) patch.kind = kind
    if (form.has('version') && form.get('version') !== item.version) patch.version = String(form.get('version'))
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
        {item.kind === 'movie' && (
          <label>
            Version, empty for the usual one
            <input name="version" defaultValue={item.version} maxLength={100} placeholder="Director’s Cut" />
          </label>
        )}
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
        <button type="submit" className="button button-main" disabled={busy}>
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
    quiet: true,
  })
  return (
    <Dialog title="Change cover" onClose={onClose}>
      <div className="fields">
        <label>
          Image file
          <input
            type="file"
            accept="image/jpeg,image/png,image/webp,image/gif,image/avif"
            disabled={set.isPending}
            onChange={(e) => {
              const file = e.target.files?.[0]
              e.target.value = ''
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
        <Outcome action={set} busy="Loading the image…" />
      </div>
    </Dialog>
  )
}

function MergeDialog({ item, onClose, onDone }: { item: Item; onClose: () => void; onDone: (id: string) => void }) {
  const items = useItems()
  const [filter, setFilter] = useState('')
  const merge = useAction({ run: (into: string) => api<Item>('POST', `/items/${item.id}/merge`, { into }), onDone: (result) => onDone(result.id), done: 'Merged' })
  const words = filter.toLowerCase()
  const others = (items.data ?? []).filter((i) => i.id !== item.id && nameOf(i).toLowerCase().includes(words)).slice(0, 30)
  return (
    <Dialog title="Merge with another item" onClose={onClose}>
      <p>The links, history and furthest progress of “{nameOf(item)}” move to the item you choose. This can’t be undone.</p>
      <input type="search" aria-label="Filter" placeholder="Filter by title" value={filter} onChange={(e) => setFilter(e.target.value)} />
      <ul className="hits">
        {others.map((o) => (
          <li key={o.id}>
            <span className="hit-text">
              <strong>{nameOf(o)}</strong>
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
    <Dialog title={`Delete “${nameOf(item)}”?`} onClose={onClose}>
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
