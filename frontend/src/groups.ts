import { kindPlurals, kinds } from './format'
import type { Group, Item } from './types'

/** One group for each type. */
export const usualGroups: Group[] = kinds.map((kind) => ({ id: kind, name: kindPlurals[kind], kinds: [kind], tag: '' }))

const other: Group = { id: 'other', name: 'Other', kinds: [], tag: '' }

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
