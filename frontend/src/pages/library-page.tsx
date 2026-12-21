import { useMemo } from 'react'
import { Link, useSearchParams } from 'react-router'

import { messageOf } from '../api'
import { Poster } from '../components/poster'
import { kindPlurals, kinds, statuses, statusNames } from '../format'
import { useItems, useTitle } from '../hooks'
import type { Item } from '../types'

const sorts: Record<string, { name: string; compare: (a: Item, b: Item) => number }> = {
  recent: { name: 'Last watched', compare: () => 0 }, // the server's order
  added: { name: 'Newest first', compare: (a, b) => b.created_at.localeCompare(a.created_at) },
  title: { name: 'Title', compare: (a, b) => a.title.localeCompare(b.title, undefined, { numeric: true }) },
  rating: { name: 'Your rating', compare: (a, b) => (b.rating ?? 0) - (a.rating ?? 0) },
  score: { name: 'Public score', compare: (a, b) => b.score - a.score },
  year: { name: 'Year', compare: (a, b) => b.year - a.year },
}

export function LibraryPage() {
  useTitle('Library')
  const items = useItems()
  const [params, setParams] = useSearchParams()
  const kind = params.get('kind') ?? ''
  const status = params.get('status') ?? ''
  const tag = params.get('tag') ?? ''
  const query = params.get('q') ?? ''
  const sort = params.get('sort') ?? 'recent'
  const set = (key: string, value: string) =>
    setParams(
      (old) => {
        const next = new URLSearchParams(old)
        if (value) next.set(key, value)
        else next.delete(key)
        return next
      },
      { replace: true },
    )

  const all = useMemo(() => items.data ?? [], [items.data])
  const tags = useMemo(() => [...new Set(all.flatMap((i) => i.tags))].sort((a, b) => a.localeCompare(b)), [all])
  const shown = useMemo(() => {
    const words = query.toLowerCase().split(/\s+/).filter(Boolean)
    const matches = all.filter((i) => {
      if (kind && i.kind !== kind) return false
      if (status === 'favorite' ? !i.favorite : status && i.status !== status) return false
      if (tag && !i.tags.includes(tag)) return false
      const text = `${i.title} ${i.original_title} ${i.link_site} ${i.genres.join(' ')} ${i.tags.join(' ')} ${i.year}`.toLowerCase()
      return words.every((w) => text.includes(w))
    })
    return matches.sort((sorts[sort] ?? sorts.recent!).compare)
  }, [all, kind, status, tag, query, sort])

  if (items.isPending) return null
  if (items.isError) return <p className="problem">{messageOf(items.error)}</p>
  const count = (k: string) => all.filter((i) => i.kind === k).length
  return (
    <>
      <h1 className="visually-hidden">Library</h1>
      <div className="kind-tabs" role="group" aria-label="Type">
        <button type="button" aria-pressed={!kind} onClick={() => set('kind', '')}>
          All <span className="nums">{all.length}</span>
        </button>
        {kinds
          .filter((k) => count(k) > 0)
          .map((k) => (
            <button key={k} type="button" aria-pressed={kind === k} onClick={() => set('kind', k)}>
              {kindPlurals[k]} <span className="nums">{count(k)}</span>
            </button>
          ))}
      </div>
      <div className="filters">
        <input type="search" placeholder="Filter by title, site or genre" aria-label="Filter" value={query} onChange={(e) => set('q', e.target.value)} />
        <select aria-label="Status" value={status} onChange={(e) => set('status', e.target.value)}>
          <option value="">Any status</option>
          {statuses.map((s) => (
            <option key={s} value={s}>
              {statusNames[s]}
            </option>
          ))}
          <option value="favorite">Favorites</option>
        </select>
        {tags.length > 0 && (
          <select aria-label="Tag" value={tag} onChange={(e) => set('tag', e.target.value)}>
            <option value="">Any tag</option>
            {tags.map((t) => (
              <option key={t}>{t}</option>
            ))}
          </select>
        )}
        <select aria-label="Sort by" value={sort} onChange={(e) => set('sort', e.target.value === 'recent' ? '' : e.target.value)}>
          {Object.entries(sorts).map(([key, s]) => (
            <option key={key} value={key}>
              {s.name}
            </option>
          ))}
        </select>
      </div>
      {shown.length === 0 ? (
        <p className="muted">
          {all.length === 0 ? (
            <>
              Your library is empty. <Link to="/add">Add a title</Link> or <Link to="/import">import your tabs</Link>.
            </>
          ) : (
            'Nothing matches these filters.'
          )}
        </p>
      ) : (
        <div className="grid">
          {shown.map((item) => (
            <Poster key={item.id} item={item} />
          ))}
        </div>
      )}
    </>
  )
}
