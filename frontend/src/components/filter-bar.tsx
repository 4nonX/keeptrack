import { useEffect, useRef, type ReactNode } from 'react'

import type { Filters, SetFilter } from '../filters'
import { kindPlurals, kinds, listStatusName, statuses } from '../format'
import { sorts } from '../sorts'
import type { Item } from '../types'

interface FilterBarProps {
  /** Everything that can be shown, before filtering. */
  items: Item[]
  filters: Filters
  set: SetFilter
  /** The order without a pick: a key of sorts, or empty where each section has its own. */
  usualSort: string
  /** Leaves out the choice of a status, for pages that are divided by it. */
  noStatus?: boolean
  /** A tag that everything here has. */
  commonTag?: string
  children?: ReactNode
}

const distinct = (values: string[]) => [...new Set(values)].sort((a, b) => a.localeCompare(b))

/** Tabs for the types, and below them a search field with the other filters. */
export function FilterBar({ items, filters, set, usualSort, noStatus = false, commonTag = '', children }: FilterBarProps) {
  const { kind, status, tag, site, query, sort } = filters
  const tags = distinct(items.flatMap((i) => i.tags)).filter((t) => t.toLowerCase() !== commonTag.toLowerCase())
  const sites = distinct(items.flatMap((i) => i.sites))
  const ofKind = kind ? items.filter((i) => i.kind === kind) : items
  const count = (k: string) => items.filter((i) => i.kind === k).length
  return (
    <>
      <div className="kind-tabs" role="group" aria-label="Type">
        <button type="button" aria-pressed={!kind} onClick={() => set('kind', '')}>
          All <span className="nums">{items.length}</span>
        </button>
        {kinds
          .filter((k) => count(k) > 0 || k === kind)
          .map((k) => (
            <button key={k} type="button" aria-pressed={kind === k} onClick={() => set('kind', k)}>
              {kindPlurals[k]} <span className="nums">{count(k)}</span>
            </button>
          ))}
      </div>
      <div className="filters">
        <SearchField value={query} onChange={(text) => set('q', text)} />
        {!noStatus && (
          <select aria-label="Status" value={status} onChange={(e) => set('status', e.target.value)}>
            <option value="">Any status</option>
            {statuses.map((s) => (
              <option key={s} value={s}>
                {listStatusName(ofKind, s)}
              </option>
            ))}
            <option value="favorite">Favorites</option>
          </select>
        )}
        {(tags.length > 0 || tag) && (
          <select aria-label="Tag" value={tag} onChange={(e) => set('tag', e.target.value)}>
            <option value="">Any tag</option>
            {tags.map((t) => (
              <option key={t}>{t}</option>
            ))}
          </select>
        )}
        {(sites.length > 1 || site) && (
          <select aria-label="Site" value={site} onChange={(e) => set('site', e.target.value)}>
            <option value="">Any site</option>
            {sites.map((s) => (
              <option key={s}>{s}</option>
            ))}
          </select>
        )}
        <select aria-label="Sort by" value={sort || usualSort} onChange={(e) => set('sort', e.target.value === usualSort ? '' : e.target.value)}>
          {!usualSort && <option value="">Usual order</option>}
          {Object.entries(sorts).map(([key, s]) => (
            <option key={key} value={key}>
              {s.name}
            </option>
          ))}
        </select>
        {children}
      </div>
    </>
  )
}

/** Keeps its own text, because the address follows too slowly for quick typing. */
function SearchField({ value, onChange }: { value: string; onChange: (text: string) => void }) {
  const ref = useRef<HTMLInputElement>(null)
  useEffect(() => {
    // Something else changed it, such as a link that leaves the filters out.
    if (ref.current && ref.current !== document.activeElement) ref.current.value = value
  }, [value])
  return <input ref={ref} type="search" placeholder="Filter by title, site or genre" aria-label="Filter" defaultValue={value} onChange={(e) => onChange(e.target.value)} />
}
