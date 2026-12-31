import { Bookmark, Globe, Import, LibraryBig, Play, Settings, type LucideIcon } from 'lucide-react'

import { t } from './language'
import type { Item, Page } from './types'

const builtIn: Record<string, { name: string; to: string; icon: LucideIcon }> = {
  watch: { name: t('Watch'), to: '/', icon: Play },
  library: { name: t('Library'), to: '/library', icon: LibraryBig },
  sites: { name: t('Sites'), to: '/sites', icon: Globe },
  import: { name: t('Import'), to: '/import', icon: Import },
  settings: { name: t('Settings'), to: '/settings', icon: Settings },
}

/** The menu before it is loaded, or when that fails. */
export const usualPages: Page[] = Object.keys(builtIn).map((id) => ({ id }))

/** Name, address and icon of a page. */
export const entryOf = (page: Page) => builtIn[page.id] ?? { name: page.name ?? '', to: `/page/${page.id}`, icon: Bookmark }

const sameTag = (a: string, b: string) => a.toLowerCase() === b.toLowerCase()

/** A page that the person made shows the items tagged with its name. */
export const isOn = (item: Item, page: Page) => item.tags.some((t) => sameTag(t, page.name ?? ''))

/** The tags of an item after putting it on a page or taking it off. */
export const tagsWith = (item: Item, page: Page, on: boolean) => [...item.tags.filter((t) => !sameTag(t, page.name ?? '')), ...(on ? [page.name ?? ''] : [])]
