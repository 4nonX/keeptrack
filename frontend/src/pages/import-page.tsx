import { useEffect, useState, type ChangeEvent } from 'react'
import { Link } from 'react-router'

import { api } from '../api'
import { Outcome } from '../components/outcome'
import { Words } from '../components/words'
import { kindNames, kinds, nameOf } from '../format'
import { useAction, useTitle } from '../hooks'
import { t } from '../language'
import type { ImportEntry, ImportSummary, Kind } from '../types'

interface Row {
  entry: ImportEntry
  keep: boolean
  title: string
  kind: Kind
  /** null when it is not known. Season 0 holds the specials. */
  season: number | null
  episode: number | null
}

const seasonOf = (entry: ImportEntry) => (entry.detection.special ? 0 : entry.detection.season || null)
const episodeOf = (entry: ImportEntry) => entry.detection.episode || null
const numberIn = (field: HTMLInputElement) => (field.value === '' ? null : Number(field.value))

const counted = (s: ImportSummary) =>
  [t('{n} added', { n: s.added }), s.updated ? t('{n} updated', { n: s.updated }) : '', s.skipped ? t('{n} skipped', { n: s.skipped }) : ''].filter(Boolean).join(', ')

const finished = (summary: ImportSummary) => (
  <Words
    text={summary.source ? '{source} import finished: {counts}. Cover art arrives in the background. <0>Open the library</0>' : 'Import finished: {counts}. Cover art arrives in the background. <0>Open the library</0>'}
    tags={[<Link to="/library" />]}
    values={{ source: summary.source, counts: counted(summary) }}
  />
)

export function ImportPage() {
  useTitle(t('Import'))
  const [text, setText] = useState('')
  const [rows, setRows] = useState<Row[]>([])
  const [user, setUser] = useState('')

  const parse = useAction({
    run: (input: string) => api<ImportEntry[]>('POST', '/import/parse', { text: input }),
    quiet: true,
    onDone: (entries) => {
      setRows(
        entries.map((entry) => ({
          entry,
          keep: true,
          title: entry.detection.title,
          kind: entry.detection.kind,
          season: seasonOf(entry),
          episode: episodeOf(entry),
        })),
      )
    },
  })
  const save = useAction({
    run: () =>
      api<ImportSummary>('POST', '/import/links', {
        entries: rows
          .filter((r) => r.keep)
          .map((r) => ({
            page: { url: r.entry.url, title: r.entry.page_title },
            title: r.title === r.entry.detection.title ? '' : r.title,
            kind: r.kind === r.entry.detection.kind ? '' : r.kind,
            season: r.season ?? 0,
            episode: r.episode ?? 0,
            special: r.season === 0,
            corrected: r.season !== seasonOf(r.entry) || r.episode !== episodeOf(r.entry),
          })),
      }),
    onDone: () => {
      setRows([])
      setText('')
    },
    done: t('Import finished'),
  })
  const anilist = useAction({ run: () => api<ImportSummary>('POST', '/import/anilist', { username: user }), done: t('Import finished'), quiet: true })
  const file = useAction({ run: (chosen: File) => api<ImportSummary>('POST', `/import/file?name=${encodeURIComponent(chosen.name)}`, chosen), done: t('Import finished'), quiet: true })

  const reviewing = rows.length > 0
  useEffect(() => {
    if (reviewing) window.scrollTo(0, 0)
  }, [reviewing])
  const read = (input: string) => {
    save.reset()
    parse.mutate(input)
  }

  const change = (index: number, patch: Partial<Row>) => setRows((old) => old.map((r, i) => (i === index ? { ...r, ...patch } : r)))
  const readFile = async (event: ChangeEvent<HTMLInputElement>) => {
    const chosen = event.target.files?.[0]
    event.target.value = ''
    if (chosen) read(await chosen.text())
  }

  const kept = rows.filter((r) => r.keep).length
  if (reviewing)
    return (
      <section>
        <h1>{t('Check what was found')}</h1>
        <p className="muted">{t('Fix anything that was read wrong. Season 0 is for specials. Tabs of the same show become one item at the latest episode.')}</p>
        <ul className="review">
          {rows.map((row, i) => {
            const episodic = row.kind === 'anime' || row.kind === 'tv'
            return (
              <li key={row.entry.url} className={row.keep ? '' : 'off'}>
                <input type="checkbox" checked={row.keep} aria-label={t('Import {name}', { name: row.title })} onChange={(e) => change(i, { keep: e.target.checked })} />
                <div className="review-title">
                  <input value={row.title} aria-label={t('Title')} onChange={(e) => change(i, { title: e.target.value })} />
                  <a className="muted" href={row.entry.url} target="_blank" rel="noreferrer" title={row.entry.page_title}>
                    {row.entry.url}
                  </a>
                  {row.entry.known && <span className="known">{t('Already in your library as {name}', { name: nameOf(row.entry.known) })}</span>}
                </div>
                <select value={row.kind} aria-label={t('Type')} onChange={(e) => change(i, { kind: e.target.value as Kind })}>
                  {kinds.map((k) => (
                    <option key={k} value={k}>
                      {kindNames[k]}
                    </option>
                  ))}
                </select>
                {episodic && (
                  <span className="review-numbers">
                    <label>
                      <span aria-hidden>{t('S')}</span>
                      <span className="visually-hidden">{t('Season')}</span>
                      <input type="number" min={0} value={row.season ?? ''} title={t('0 for specials')} onChange={(e) => change(i, { season: numberIn(e.target) })} />
                    </label>
                    <label>
                      <span aria-hidden>{t('E')}</span>
                      <span className="visually-hidden">{t('Episode')}</span>
                      <input type="number" min={0} step="any" value={row.episode ?? ''} onChange={(e) => change(i, { episode: numberIn(e.target) })} />
                    </label>
                  </span>
                )}
              </li>
            )
          })}
        </ul>
        <div className="sticky-actions">
          <button type="button" className="button" onClick={() => setRows([])}>
            {t('Cancel')}
          </button>
          <button type="button" className="button button-main" disabled={kept === 0 || save.isPending} onClick={() => save.mutate()}>
            {save.isPending ? t('Importing…') : t('Import {n} pages', { n: kept })}
          </button>
        </div>
      </section>
    )

  return (
    <section className="narrow">
      <h1>{t('Import')}</h1>
      <section>
        <h2>{t('Open tabs and links')}</h2>
        <p className="muted">
          <Words
            text="The <0>browser extension</0> reads your open tabs for you. Without it, paste addresses here, one per line, with or without titles."
            tags={[<Link to="/settings#extension" />]}
          />
        </p>
        <label className="visually-hidden" htmlFor="links">
          {t('Links')}
        </label>
        <textarea id="links" rows={8} value={text} onChange={(e) => setText(e.target.value)} placeholder={'https://example.com/show/episode-5\nhttps://www.youtube.com/watch?v=…'} />
        <div className="row">
          <button type="button" className="button button-main" disabled={!text.trim() || parse.isPending} onClick={() => read(text)}>
            {parse.isPending ? t('Reading…') : t('Read links')}
          </button>
          <label className="button file-button">
            {t('Open a bookmarks file')}
            <input type="file" accept=".html,.htm,.txt,.md" onChange={(e) => void readFile(e)} />
          </label>
        </div>
        <Outcome action={parse} />
        <Outcome action={save}>{finished}</Outcome>
      </section>
      <section>
        <h2>{t('List from another service')}</h2>
        <p>{t('Choose the file you exported there. KeepTrack recognises it by itself, and importing it again later adds nothing twice.')}</p>
        <ul className="sources">
          <li>
            <strong>Goodreads</strong>: {t('My Books, Import and export, Export Library')}
          </li>
          <li>
            <strong>Letterboxd</strong>: {t('Settings, Data, Export your data. Choose the whole .zip.')}
          </li>
          <li>
            <strong>IMDb</strong>: {t('Export on your ratings or watchlist page. Rated titles count as watched.')}
          </li>
          <li>
            <strong>StoryGraph</strong>: {t('Manage account, Export StoryGraph library')}
          </li>
          <li>
            <strong>MyAnimeList</strong>: {t('Profile, Export. Many anime sites offer the same format.')}
          </li>
        </ul>
        <div className="row">
          <label className="button file-button">
            {file.isPending ? t('Importing…') : t('Choose file')}
            <input
              type="file"
              accept=".csv,.zip,.xml,.gz"
              disabled={file.isPending}
              onChange={(e) => {
                const chosen = e.target.files?.[0]
                e.target.value = ''
                if (chosen) file.mutate(chosen)
              }}
            />
          </label>
        </div>
        <Outcome action={file} busy={t('Importing your file. A long list can take a few minutes.')}>
          {finished}
        </Outcome>
        <p className="muted">
          <Words text="Using more than one service side by side? <0>Connect them</0> and they stay in step without files." tags={[<Link to="/connections" />]} />
        </p>
      </section>
      <section>
        <h2>{t('AniList profile')}</h2>
        <p className="muted">{t('Your AniList list has to be public. No password is needed.')}</p>
        <form
          className="joined"
          onSubmit={(e) => {
            e.preventDefault()
            anilist.mutate()
          }}
        >
          <input aria-label={t('AniList user name')} placeholder={t('User name')} required value={user} onChange={(e) => setUser(e.target.value)} />
          <button type="submit" className="button" disabled={anilist.isPending}>
            {anilist.isPending ? t('Importing…') : t('Import')}
          </button>
        </form>
        <Outcome action={anilist} busy={t('Importing your AniList list. A long one can take a few minutes.')}>
          {finished}
        </Outcome>
      </section>
    </section>
  )
}
