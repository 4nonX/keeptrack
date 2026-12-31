import { Pencil } from 'lucide-react'
import { useEffect, useRef, type ReactNode } from 'react'
import type { Filters, SetFilter } from '../filters'
import { listStatusName, statuses } from '../format'
import { findGroup, grouped, groupName } from '../groups'
import { locale, t } from '../language'
import { useLook } from '../look'
import { sorts } from '../sorts'
import type { Item } from '../types'
import { IconLink } from './ui/button'
import { Select } from './ui/field'
import { Tabs } from './ui/tabs'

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

const distinct = (values: string[]) => [...new Set(values)].sort((a, b) => a.localeCompare(b, locale))

/** Tabs for the groups, and below them a search field with the other filters. */
export function FilterBar({ items, filters, set, usualSort, noStatus = false, commonTag = '', children }: FilterBarProps) {
  const { kind, status, tag, site, query, sort } = filters
  const tags = distinct(items.flatMap((i) => i.tags)).filter((t) => t.toLowerCase() !== commonTag.toLowerCase())
  const sites = distinct(items.flatMap((i) => i.sites))
  const { groups } = useLook().look
  const tabs = grouped(items, groups)
  const picked = findGroup(kind, groups)
  const ofKind = picked ? (tabs.find((t) => t.group.id === kind)?.items ?? []) : items
  if (picked && ofKind.length === 0) tabs.push({ group: picked, items: [] })
  return (
    <>
      <Tabs
        label={t('Group')}
        value={kind}
        onPick={(value) => set('kind', value)}
        options={[{ value: '', name: t('All'), count: items.length }, ...tabs.map(({ group, items: its }) => ({ value: group.id, name: groupName(group), count: its.length }))]}
      >
        <IconLink quiet icon={Pencil} label={t('Edit groups')} to="/customize#groups" />
      </Tabs>
      <div className="filters">
        <SearchField value={query} onChange={(text) => set('q', text)} />
        {!noStatus && (
          <Select aria-label={t('Status')} value={status} onChange={(e) => set('status', e.target.value)}>
            <option value="">{t('Any status')}</option>
            {statuses.map((s) => (
              <option key={s} value={s}>
                {listStatusName(ofKind, s)}
              </option>
            ))}
            <option value="favorite">{t('Favorites')}</option>
          </Select>
        )}
        {(tags.length > 0 || tag) && (
          <Select aria-label={t('Tag')} value={tag} onChange={(e) => set('tag', e.target.value)}>
            <option value="">{t('Any tag')}</option>
            {tags.map((t) => (
              <option key={t}>{t}</option>
            ))}
          </Select>
        )}
        {(sites.length > 1 || site) && (
          <Select aria-label={t('Site')} value={site} onChange={(e) => set('site', e.target.value)}>
            <option value="">{t('Any site')}</option>
            {sites.map((s) => (
              <option key={s}>{s}</option>
            ))}
          </Select>
        )}
        <Select aria-label={t('Sort by')} value={sort || usualSort} onChange={(e) => set('sort', e.target.value === usualSort ? '' : e.target.value)}>
          {!usualSort && <option value="">{t('Usual order')}</option>}
          {Object.entries(sorts).map(([key, s]) => (
            <option key={key} value={key}>
              {s.name}
            </option>
          ))}
        </Select>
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
  return <input ref={ref} type="search" placeholder={t('Filter by title, site or genre')} aria-label={t('Filter')} defaultValue={value} onChange={(e) => onChange(e.target.value)} />
}
