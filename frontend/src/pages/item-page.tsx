import { useQueryClient } from '@tanstack/react-query'
import { Check as CheckMark, ChevronLeft, ChevronRight, ExternalLink, Heart, Minus, Plus, RotateCcw, Trash2, type LucideIcon } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router'

import { ApiError, api, messageOf } from '../api'
import { Cover } from '../components/cover'
import { Dialog } from '../components/dialog'
import { Outcome } from '../components/outcome'
import { progressText, Ticks } from '../components/progress'
import { TitleSearch } from '../components/title-search'
import { Button, ButtonAnchor, FileButton, IconButton, TextButton } from '../components/ui/button'
import { Check, Field, FieldLabel, InlineForm, Select } from '../components/ui/field'
import { Actions, Notice, Section } from '../components/ui/layout'
import { List, ListRow, RowButton } from '../components/ui/list'
import { Rating } from '../components/ui/rating'
import { ago, airs, clock, episodeLabel, isEpisodic, kindNames, kinds, nameOf, onDate, openTarget, statuses, statusName } from '../format'
import { useAction, useItem, useItems, usePages, useTitle } from '../hooks'
import { inSentence, locale, said, t } from '../language'
import { isOn, tagsWith } from '../menu'
import type { Detail, Episode, Item, Kind, Numbering, Page, Status, Watch } from '../types'

type Patch = Partial<Pick<Item, 'title' | 'version' | 'kind' | 'status' | 'favorite' | 'notes' | 'tags' | 'total_episodes' | 'progress_season' | 'progress_episode'>> & { rating?: number }
const score = new Intl.NumberFormat(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1 })

type Panel = '' | 'match' | 'cover' | 'merge' | 'delete' | 'edit' | 'viewing' | 'version'

const databases: Record<string, string> = { anilist: 'AniList', tvmaze: 'TVmaze', cinemeta: 'IMDb', tmdb: 'TMDB', openlibrary: 'Open Library' }

export function ItemPage() {
  const { id = '' } = useParams()
  const item = useItem(id)
  useTitle(item.data ? nameOf(item.data) : '')
  if (item.isPending) return null
  if (item.isError) return <p className="problem">{item.error instanceof ApiError && item.error.status === 404 ? t('This item is no longer in your library.') : messageOf(item.error)}</p>
  return <ItemView key={item.data.id} item={item.data} />
}

function ItemView({ item }: { item: Detail }) {
  const navigate = useNavigate()
  const [panel, setPanel] = useState<Panel>('')
  const close = () => setPanel('')
  const update = useAction({ run: (patch: Patch) => api<Item>('PATCH', `/items/${item.id}`, patch) })
  const edit = useAction({ run: (patch: Patch) => api<Item>('PATCH', `/items/${item.id}`, patch), done: t('Saved') })
  const advance = useAction({ run: (delta: 1 | -1) => api<Item>('POST', `/items/${item.id}/advance`, { delta }) })
  const refresh = useAction({ run: () => api<Item>('POST', `/items/${item.id}/refresh`), done: t('Looking it up again') })
  const rewatch = useAction({ run: (start: boolean) => api<Item>(start ? 'POST' : 'DELETE', `/items/${item.id}/rewatch`) })
  const library = useItems()
  const cuts = item.kind === 'movie' && item.provider ? (library.data ?? []).filter((i) => i.id !== item.id && i.provider === item.provider && i.provider_id === item.provider_id) : []
  const target = openTarget(item)
  const again = item.kind === 'book' ? t('Read again') : t('Watch again')
  const facts = [
    kindNames[item.kind],
    item.year || '',
    item.kind === 'book' && item.total_episodes ? t('{n} pages', { n: item.total_episodes }) : '',
    item.runtime_minutes ? t('{minutes} min', { minutes: item.runtime_minutes }) : '',
    item.score ? t('rated {score}', { score: score.format(item.score / 10) }) : '',
    item.rewatches > 0 ? t(item.kind === 'book' ? 'read {n} times' : 'watched {n} times', { n: item.rewatches + 1 }) : '',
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
          {item.original_title && item.original_title !== item.title && <p className="muted">{item.kind === 'book' ? t('by {author}', { author: item.original_title }) : item.original_title}</p>}
          <p>{facts.join(', ')}</p>
          {item.genres.length > 0 && <p className="muted">{item.genres.join(', ')}</p>}
          {cuts.length > 0 && (
            <p>
              {t('Other versions:')}{' '}
              {cuts.map((cut, i) => (
                <span key={cut.id}>
                  {i > 0 && ', '}
                  <Link to={`/item/${cut.id}`}>{cut.version || t('Usual version')}</Link>
                </span>
              ))}
            </p>
          )}
          <Actions>
            {target && (
              <ButtonAnchor variant="main" icon={ExternalLink} href={target.url} target="_blank" rel="noreferrer">
                {target.label}
              </ButtonAnchor>
            )}
            <Select aria-label={t('Status')} value={item.status} onChange={(e) => update.mutate({ status: e.target.value as Status })}>
              {statuses.map((s) => (
                <option key={s} value={s}>
                  {statusName(item, s)}
                </option>
              ))}
            </Select>
            <IconButton icon={Heart} aria-pressed={item.favorite} label={t('Favorite')} onClick={() => update.mutate({ favorite: !item.favorite })} />
            {item.status === 'completed' && item.kind !== 'link' && (
              <Button icon={RotateCcw} disabled={rewatch.isPending} onClick={() => rewatch.mutate(true)}>
                {again}
              </Button>
            )}
          </Actions>
        </header>
      </div>

      {item.rewatching && (
        <Notice>
          {t(
            item.kind === 'book'
              ? 'You are reading this for the {nth} time. What you read before is still in the history.'
              : 'You are watching this for the {nth} time. What you watched before is still in the history.',
            { nth: item.rewatches + 2 },
          )}{' '}
          <TextButton disabled={rewatch.isPending} onClick={() => rewatch.mutate(false)}>
            {t('Stop, and mark it as completed again')}
          </TextButton>
        </Notice>
      )}
      {item.meta_state === 'pending' && (
        <Notice>
          {item.meta_error ? t('The title database did not answer, so this will be retried. Reason: {reason}.', { reason: said(item.meta_error) }) : t('Looking up cover art and details…')}
        </Notice>
      )}
      {item.meta_state === 'unmatched' && (
        <Notice>
          {t('No database entry matched this title.')} <TextButton onClick={() => setPanel('match')}>{t('Find it yourself')}</TextButton>
        </Notice>
      )}

      <div className="item-columns">
        <div>
          {isEpisodic(item) && (
            <Section title={t('Progress')}>
              <div className="stepper">
                <IconButton icon={Minus} label={t('One episode back')} disabled={advance.isPending || item.watched_count === 0} onClick={() => advance.mutate(-1)} />
                <strong className="nums">{progressText(item) || t('Not started')}</strong>
                <IconButton icon={Plus} label={t('One episode forward')} disabled={advance.isPending || item.next_episode === 0} onClick={() => advance.mutate(1)} />
              </div>
              <Ticks item={item} />
              {item.next_airs_at && (
                <p className="muted">
                  {item.next_air_episode
                    ? t('Episode {episode} airs {when}', { episode: item.next_air_episode, when: airs(item.next_airs_at) })
                    : t('The next episode airs {when}', { when: airs(item.next_airs_at) })}
                </p>
              )}
              {episodes.length > 0 && <Episodes item={item} episodes={episodes} onPick={(season, episode) => update.mutate({ progress_season: season, progress_episode: episode })} />}
            </Section>
          )}
          {item.kind === 'book' && <Pages item={item} save={(page) => edit.mutate({ progress_episode: page })} />}
          {!isEpisodic(item) && item.duration_seconds > 0 && (
            <Section title={t('Progress')}>
              <p className="nums">{t('{time} of {length}', { time: clock(item.position_seconds), length: clock(item.duration_seconds) })}</p>
              <Ticks item={item} />
            </Section>
          )}
          {(item.description || item.simkl_url) && (
            <Section title={t('About')}>
              {item.description && <p className="description">{item.description}</p>}
              {item.description && item.provider_url && item.provider !== 'youtube' && (
                <p>
                  <a href={item.provider_url} target="_blank" rel="noreferrer">
                    {t('More on {name}', { name: databases[item.provider] ?? item.provider })}
                  </a>
                </p>
              )}
              {item.simkl_url && (
                <p>
                  <a href={item.simkl_url} target="_blank" rel="noreferrer">
                    {t('More on {name}', { name: 'Simkl' })}
                  </a>
                </p>
              )}
            </Section>
          )}
          {item.kind !== 'link' && <History item={item} history={history} onAdd={() => setPanel('viewing')} />}
        </div>

        <aside>
          <Links item={item} links={links} />
          {numbering.length > 0 && <Counting item={item} rules={numbering} />}
          <OnPages item={item} />
          <Section title={<span id="rating-label">{t('Your rating')}</span>}>
            <Rating labelledBy="rating-label" value={item.rating ?? 0} onPick={(rating) => update.mutate({ rating })} />
          </Section>
          <Notes item={item} save={(patch) => edit.mutate(patch)} />
          <Section title={t('Manage')}>
            <div className="stack">
              <Button onClick={() => setPanel('edit')}>{t('Edit title and type')}</Button>
              {item.kind === 'movie' && item.provider && <Button onClick={() => setPanel('version')}>{t('Add another version')}</Button>}
              {item.kind !== 'link' && item.kind !== 'video' && <Button onClick={() => setPanel('match')}>{item.kind === 'book' ? t('Wrong book? Match again') : t('Wrong show? Match again')}</Button>}
              <Button onClick={() => setPanel('cover')}>{t('Change cover')}</Button>
              <Button onClick={() => setPanel('merge')}>{t('Merge with another item')}</Button>
              <Button disabled={refresh.isPending} onClick={() => refresh.mutate()}>
                {t('Refresh details')}
              </Button>
              <Button variant="danger" icon={Trash2} onClick={() => setPanel('delete')}>
                {t('Delete')}
              </Button>
            </div>
          </Section>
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
    <Section title={t('Progress')}>
      <form
        className="stepper"
        key={item.progress_episode}
        onSubmit={(e) => {
          e.preventDefault()
          save(Number(new FormData(e.currentTarget).get('page')))
        }}
      >
        <label htmlFor="page">{t('On page')}</label>
        <input id="page" name="page" type="number" min={0} max={item.total_episodes || 10000} defaultValue={item.progress_episode} />
        {item.total_episodes > 0 && <span className="muted">{t('of {total}', { total: item.total_episodes })}</span>}
        <Button type="submit">{t('Save')}</Button>
      </form>
      <Ticks item={item} />
    </Section>
  )
}

function Episodes({ item, episodes, onPick }: { item: Item; episodes: Episode[]; onPick: (season: number, episode: number) => void }) {
  const seasons = [...new Set(episodes.map((e) => e.season))]
  const [season, setSeason] = useState(() => (seasons.includes(item.next_season) ? item.next_season : (seasons.at(-1) ?? 1)))
  const index = seasons.indexOf(season)
  const isSeen = (e: Episode) => e.season < item.progress_season || (e.season === item.progress_season && e.number <= item.progress_episode)
  const step = (by: number, label: string, Icon: LucideIcon) => (
    <IconButton icon={Icon} label={label} disabled={seasons[index + by] === undefined} onClick={() => setSeason(seasons[index + by] ?? season)} />
  )
  return (
    <>
      <div className="season-head">
        {step(-1, t('Previous season'), ChevronLeft)}
        <h3>{t('Season {season}', { season })}</h3>
        {step(1, t('Next season'), ChevronRight)}
      </div>
      <ol className="episodes">
        {episodes
          .filter((e) => e.season === season)
          .map((e) => {
            const seen = isSeen(e)
            const future = e.airs_at !== null && new Date(e.airs_at) > new Date()
            return (
              <li key={e.number} className={seen ? 'seen' : future ? 'unaired' : ''}>
                <RowButton
                  aria-pressed={seen}
                  title={seen ? t('Mark this and later episodes as not watched') : t('Mark as watched up to here')}
                  onClick={() => onPick(e.season, seen ? e.number - 1 : e.number)}
                >
                  <span className="nums">{e.number}</span>
                  <span>{e.name}</span>
                  {seen ? <CheckMark aria-hidden /> : <span className="muted">{e.airs_at ? onDate(e.airs_at) : ''}</span>}
                </RowButton>
              </li>
            )
          })}
      </ol>
    </>
  )
}

function Links({ item, links }: { item: Detail; links: NonNullable<Detail['links']> }) {
  const [url, setUrl] = useState('')
  const add = useAction({ run: () => api('POST', `/items/${item.id}/links`, { url }), onDone: () => setUrl(''), done: t('Link added') })
  const remove = useAction({ run: (link: string) => api('DELETE', `/items/${item.id}/links/${link}`), done: t('Link removed') })
  return (
    <Section title={item.kind === 'book' ? t('Links') : t('Where you watch it')}>
      <List>
        {links.map((link) => (
          <ListRow
            key={link.id}
            title={
              <a href={link.url} target="_blank" rel="noreferrer" title={link.page_title || link.url}>
                {link.site}
              </a>
            }
            note={
              <>
                {link.episode > 0 && `${link.season === 0 ? t('special {episode}', { episode: link.episode }) : t('ep. {episode}', { episode: link.episode })}, `}
                {ago(link.visited_at)}
              </>
            }
          >
            <IconButton quiet icon={Trash2} label={t('Remove {name}', { name: link.site })} onClick={() => remove.mutate(link.id)} />
          </ListRow>
        ))}
      </List>
      <InlineForm onSubmit={() => add.mutate()}>
        <input type="url" required placeholder="https://" aria-label={t('Address of a page')} value={url} onChange={(e) => setUrl(e.target.value)} />
        <Button type="submit" disabled={add.isPending}>
          {t('Add')}
        </Button>
      </InlineForm>
    </Section>
  )
}

function History({ item, history, onAdd }: { item: Item; history: Watch[]; onAdd: () => void }) {
  const [all, setAll] = useState(false)
  const remove = useAction({ run: (w: Watch) => api<Item>('DELETE', `/items/${item.id}/history/${w.id}`), done: t('Removed from the history') })
  const name = (w: Watch) => {
    if (w.episode > 0) return episodeLabel(item, w.season, w.episode)
    return isEpisodic(item) ? t('Finished') : item.title
  }
  const shown = all ? history : history.slice(0, 30)
  return (
    <Section title={t('History')} aside={<TextButton onClick={onAdd}>{t('Add an entry')}</TextButton>}>
      {history.length === 0 && <p className="muted">{item.kind === 'book' ? t('No days are noted yet.') : t('Nothing has been watched yet.')}</p>}
      <List className="history">
        {shown.map((w) => (
          <ListRow
            key={w.id}
            title={
              <>
                {name(w)}
                {w.times > 1 && <span className="muted">, {t('{nth} time', { nth: w.times })}</span>}
                {!w.finished && w.duration_seconds > 0 && <span className="muted nums"> {t('stopped at {time}', { time: clock(w.position_seconds) })}</span>}
              </>
            }
            note={
              <>
                {w.site && `${w.site}, `}
                {ago(w.last_at)}
              </>
            }
          >
            {w.resume_url && (
              <a className="nums" href={w.resume_url} target="_blank" rel="noreferrer">
                {t('Resume at {time}', { time: clock(w.position_seconds) })}
              </a>
            )}

            <IconButton quiet icon={Trash2} label={t('Remove {name} from the history', { name: name(w) })} disabled={remove.isPending} onClick={() => remove.mutate(w)} />
          </ListRow>
        ))}
      </List>
      {shown.length < history.length && <Button onClick={() => setAll(true)}>{t('Show all {n}', { n: history.length })}</Button>}
    </Section>
  )
}

/** What was learnt about the numbers of a site, in words. */
function counting(item: Item, rule: Numbering): string {
  const seen = rule.season > 1 ? t('Season {season}, episode {episode}', { season: rule.season, episode: rule.from }) : t('Episode {episode}', { episode: rule.from })
  if (rule.shift === 0 && Math.max(rule.season, 1) === rule.to_season) return t('The site’s own numbers are right')
  return t('{there} there is {here} here, and so on', { there: seen, here: inSentence(episodeLabel(item, rule.to_season, rule.from + rule.shift)) })
}

/** The corrections that KeepTrack applies to the episode numbers of a site. */
function Counting({ item, rules }: { item: Item; rules: Numbering[] }) {
  const forget = useAction({ run: (rule: Numbering) => api('DELETE', `/items/${item.id}/numbering/${rule.id}`), done: t('Forgotten') })
  return (
    <Section title={t('Episode numbers')}>
      <p className="muted">{t('Learnt from your corrections.')}</p>
      <List className="history">
        {rules.map((rule) => (
          <ListRow key={rule.id} title={rule.site} note={counting(item, rule)}>
            <IconButton quiet icon={Trash2} label={t('Forget the correction for {name}', { name: rule.site })} disabled={forget.isPending} onClick={() => forget.mutate(rule)} />
          </ListRow>
        ))}
      </List>
    </Section>
  )
}

function ViewingDialog({ item, onClose }: { item: Item; onClose: () => void }) {
  const today = new Date()
  const day = [today.getFullYear(), String(today.getMonth() + 1).padStart(2, '0'), String(today.getDate()).padStart(2, '0')].join('-')
  const add = useAction({
    run: (viewing: { season: number; episode: number; at: string }) => api<Item>('POST', `/items/${item.id}/history`, viewing),
    onDone: onClose,
    done: t('Added to the history'),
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
    <Dialog title={t('Add to the history')} onClose={onClose}>
      <form className="fields" onSubmit={submit}>
        {item.kind === 'tv' && (
          <Field label={t('Season, 0 for specials')}>
            <input name="season" type="number" min={0} max={200} required defaultValue={item.next_season || item.progress_season} />
          </Field>
        )}
        {isEpisodic(item) && (
          <Field label={t('Episode')}>
            <input name="episode" type="number" min={0.1} max={10000} step="any" required defaultValue={item.next_episode || ''} />
          </Field>
        )}
        {item.kind === 'anime' && <Check name="special">{t('It is a special')}</Check>}
        <Field label={t('Day')}>
          <input name="day" type="date" min="1900-01-01" max={day} required defaultValue={day} />
        </Field>
        <Actions>
          <Button variant="main" type="submit" disabled={add.isPending}>
            {t('Add')}
          </Button>
        </Actions>
      </form>
    </Dialog>
  )
}

function VersionDialog({ item, onClose, onDone }: { item: Item; onClose: () => void; onDone: (id: string) => void }) {
  const add = useAction({ run: (version: string) => api<Item>('POST', `/items/${item.id}/versions`, { version }), onDone: (added) => onDone(added.id), done: t('Version added') })
  return (
    <Dialog title={t('Add another version')} onClose={onClose}>
      <form
        className="fields"
        onSubmit={(e) => {
          e.preventDefault()
          add.mutate(String(new FormData(e.currentTarget).get('version')))
        }}
      >
        <p>
          {item.version ? t('It gets its own progress, rating and history, next to the {name} version.', { name: item.version }) : t('It gets its own progress, rating and history, next to this one.')}
        </p>
        <Field label={t('Version')}>
          <input name="version" required maxLength={100} placeholder={t('Director’s Cut')} />
        </Field>
        <Actions>
          <Button variant="main" type="submit" disabled={add.isPending}>
            {t('Add')}
          </Button>
        </Actions>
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
    <Section title={t('On your pages')}>
      <div className="stack">
        {own.map((page) => (
          <Check key={page.id} checked={checked(page)} disabled={put.isPending} onChange={(e) => put.mutate({ page, on: e.target.checked })}>
            {page.name}
          </Check>
        ))}
      </div>
    </Section>
  )
}

function Notes({ item, save }: { item: Item; save: (patch: Patch) => void }) {
  return (
    <Section title={t('Notes and tags')}>
      <label className="visually-hidden" htmlFor="notes">
        {t('Notes')}
      </label>
      <textarea id="notes" rows={4} placeholder={t('Notes')} defaultValue={item.notes} key={`n${item.notes}`} onBlur={(e) => e.target.value !== item.notes && save({ notes: e.target.value })} />
      <label className="visually-hidden" htmlFor="tags">
        {t('Tags, separated by commas')}
      </label>
      <input
        id="tags"
        placeholder={t('Tags, separated by commas')}
        defaultValue={item.tags.join(', ')}
        key={`t${item.tags.join()}`}
        onBlur={(e) => e.target.value !== item.tags.join(', ') && save({ tags: e.target.value.split(',') })}
      />
    </Section>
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
    <Dialog title={t('Edit title and type')} onClose={onClose}>
      <form className="fields" onSubmit={submit}>
        <Field label={t('Title')}>
          <input name="title" defaultValue={item.title} required />
        </Field>
        {item.kind === 'movie' && (
          <Field label={t('Version, empty for the usual one')}>
            <input name="version" defaultValue={item.version} maxLength={100} placeholder={t('Director’s Cut')} />
          </Field>
        )}
        <Field label={t('Type')}>
          <Select name="kind" defaultValue={item.kind}>
            {kinds.map((k) => (
              <option key={k} value={k}>
                {kindNames[k]}
              </option>
            ))}
          </Select>
        </Field>
        {item.kind === 'book' && (
          <Field label={t('Pages in your edition, 0 if unknown')}>
            <input name="total" type="number" min={0} max={10000} defaultValue={item.total_episodes} />
          </Field>
        )}
        {isEpisodic(item) && (
          <>
            {item.kind === 'tv' && (
              <Field label={t('Watched up to season')}>
                <input name="season" type="number" min={1} max={200} defaultValue={item.progress_season} />
              </Field>
            )}
            <Field label={t('Watched up to episode')}>
              <input name="episode" type="number" min={0} max={10000} defaultValue={item.progress_episode} />
            </Field>
            {item.meta_state !== 'matched' && (
              <Field label={t('Episodes in total, 0 if unknown')}>
                <input name="total" type="number" min={0} max={10000} defaultValue={item.total_episodes} />
              </Field>
            )}
          </>
        )}
        <Actions>
          <Button variant="main" type="submit" disabled={busy}>
            {t('Save')}
          </Button>
        </Actions>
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
    done: t('Matched'),
  })
  return (
    <Dialog title={t('Which title is it?')} onClose={onClose}>
      <InlineForm onSubmit={() => setQuery(text.trim())}>
        <input aria-label={t('Title')} value={text} onChange={(e) => setText(e.target.value)} />
        <Button type="submit">{t('Search')}</Button>
      </InlineForm>
      <TitleSearch
        query={query}
        action={(hit) => (
          <Button disabled={match.isPending} onClick={() => match.mutate({ provider: hit.provider, id: hit.id })}>
            {hit.known_id && hit.known_id !== item.id ? t('Merge into this') : t('This one')}
          </Button>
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
    done: t('Cover changed'),
    quiet: true,
  })
  return (
    <Dialog title={t('Change cover')} onClose={onClose}>
      <div className="fields">
        <Actions>
          <FileButton accept="image/jpeg,image/png,image/webp,image/gif,image/avif" disabled={set.isPending} onFile={(file) => set.mutate(file)}>
            {t('Image file')}
          </FileButton>
        </Actions>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            set.mutate(url)
          }}
        >
          <FieldLabel htmlFor="cover-url">{t('Or the address of an image')}</FieldLabel>
          <div className="joined">
            <input id="cover-url" type="url" required placeholder="https://" value={url} onChange={(e) => setUrl(e.target.value)} />
            <Button type="submit" disabled={set.isPending}>
              {t('Use it')}
            </Button>
          </div>
        </form>
        <Outcome action={set} busy={t('Loading the image…')} />
      </div>
    </Dialog>
  )
}

function MergeDialog({ item, onClose, onDone }: { item: Item; onClose: () => void; onDone: (id: string) => void }) {
  const items = useItems()
  const [filter, setFilter] = useState('')
  const merge = useAction({ run: (into: string) => api<Item>('POST', `/items/${item.id}/merge`, { into }), onDone: (result) => onDone(result.id), done: t('Merged') })
  const words = filter.toLowerCase()
  const others = (items.data ?? []).filter((i) => i.id !== item.id && nameOf(i).toLowerCase().includes(words)).slice(0, 30)
  return (
    <Dialog title={t('Merge with another item')} onClose={onClose}>
      <p>{t('The links, history and furthest progress of “{name}” move to the item you choose. This can’t be undone.', { name: nameOf(item) })}</p>
      <input type="search" aria-label={t('Filter')} placeholder={t('Filter by title')} value={filter} onChange={(e) => setFilter(e.target.value)} />
      <List className="hits">
        {others.map((o) => (
          <ListRow key={o.id} title={nameOf(o)} note={kindNames[o.kind]}>
            <Button disabled={merge.isPending} onClick={() => merge.mutate(o.id)}>
              {t('Merge into this')}
            </Button>
          </ListRow>
        ))}
      </List>
    </Dialog>
  )
}

function DeleteDialog({ item, onClose, onDone }: { item: Item; onClose: () => void; onDone: () => void }) {
  const remove = useAction({ run: () => api('DELETE', `/items/${item.id}`), onDone, done: t('Deleted') })
  return (
    <Dialog title={t('Delete “{name}”?', { name: nameOf(item) })} onClose={onClose}>
      <p>{t('Its progress, history, notes and links go with it. This can’t be undone.')}</p>
      <Actions>
        <Button onClick={onClose}>{t('Keep it')}</Button>
        <Button variant="danger" disabled={remove.isPending} onClick={() => remove.mutate()}>
          {t('Delete')}
        </Button>
      </Actions>
    </Dialog>
  )
}
