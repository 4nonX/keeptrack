import { useSearchParams } from 'react-router'

import { findGroup, groupOf } from './groups'
import { useLook } from './look'
import type { Group, Item } from './types'

export interface Filters {
  /** The id of a group. */
  kind: string
  status: string
  tag: string
  site: string
  query: string
  /** Empty while the person hasn't picked an order. */
  sort: string
}

/** The filters in the address of the page, so that going back brings them back. */
export function useFilters() {
  const [params, setParams] = useSearchParams()
  const { groups } = useLook().look
  const get = (key: string) => params.get(key) ?? ''
  // An old address may name a group that is gone.
  const kind = findGroup(get('kind'), groups)?.id ?? ''
  const filters: Filters = { kind, status: get('status'), tag: get('tag'), site: get('site'), query: get('q'), sort: get('sort') }
  const set = (key: Exclude<keyof Filters, 'query'> | 'q', value: string) =>
    setParams(
      (old) => {
        const next = new URLSearchParams(old)
        if (value) next.set(key, value)
        else next.delete(key)
        return next
      },
      { replace: true },
    )
  return { filters, set }
}

export type SetFilter = ReturnType<typeof useFilters>['set']

/** The items that fit all filters, in the order they came. */
export function filtered(items: Item[], { kind, status, tag, site, query }: Filters, groups: Group[]): Item[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  return items.filter((i) => {
    if (kind && groupOf(i, groups).id !== kind) return false
    if (status === 'favorite' ? !i.favorite : status && i.status !== status) return false
    if (tag && !i.tags.includes(tag)) return false
    if (site && !i.sites.includes(site)) return false
    const text = `${i.title} ${i.version} ${i.original_title} ${i.sites.join(' ')} ${i.genres.join(' ')} ${i.tags.join(' ')} ${i.year}`.toLowerCase()
    return words.every((w) => text.includes(w))
  })
}
