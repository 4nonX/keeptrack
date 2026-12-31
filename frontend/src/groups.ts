import { kindPlurals, kinds } from './format'
import { t } from './language'
import type { Group, Item, Kind } from './types'

// Devices with different languages share the groups, so the usual names are stored in English.
const englishNames: Record<Kind, string> = { anime: 'Anime', tv: 'TV shows', movie: 'Movies', book: 'Books', video: 'Videos', link: 'Bookmarks' }

/** One group for each type. */
export const usualGroups: Group[] = kinds.map((kind) => ({ id: kind, name: englishNames[kind], kinds: [kind], tag: '' }))

const other: Group = { id: 'other', name: 'Other', kinds: [], tag: '' }

/** The name of a group in the language of the browser, unless the person named it. */
export const groupName = (group: Group): string => {
  if (group === other) return t('Other')
  const kind = kinds.find((k) => k === group.id)
  return kind && group.name === englishNames[kind] ? kindPlurals[kind] : group.name
}

/** What to store when the person leaves or enters this name. */
export const storedName = (group: Group, name: string) => (name === groupName(group) ? group.name : name)

/** The group of an item: the first with one of its tags, or else the one with its type. */
export const groupOf = (item: Item, groups: Group[]): Group =>
  groups.find((g) => g.tag && item.tags.some((t) => t.toLowerCase() === g.tag.toLowerCase())) ?? groups.find((g) => g.kinds.includes(item.kind)) ?? other

/** The items of each group, without the empty groups. Whatever is in no group comes last. */
export function grouped(items: Item[], groups: Group[]): { group: Group; items: Item[] }[] {
  const byId = new Map<string, Item[]>()
  for (const item of items) {
    const { id } = groupOf(item, groups)
    const its = byId.get(id)
    if (its) its.push(item)
    else byId.set(id, [item])
  }
  return [...groups, other].flatMap((group) => {
    const its = byId.get(group.id)
    return its ? [{ group, items: its }] : []
  })
}

/** The group with this id, unless it is gone. */
export const findGroup = (id: string, groups: Group[]) => [...groups, other].find((g) => g.id === id)
