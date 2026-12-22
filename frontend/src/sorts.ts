import type { Item } from './types'

export const sorts: Record<string, { name: string; compare: (a: Item, b: Item) => number }> = {
  recent: { name: 'Recent activity', compare: () => 0 }, // the server's order
  added: { name: 'Newest first', compare: (a, b) => b.created_at.localeCompare(a.created_at) },
  title: { name: 'Title', compare: (a, b) => a.title.localeCompare(b.title, undefined, { numeric: true }) },
  rating: { name: 'Your rating', compare: (a, b) => (b.rating ?? 0) - (a.rating ?? 0) },
  score: { name: 'Public score', compare: (a, b) => b.score - a.score },
  year: { name: 'Year', compare: (a, b) => b.year - a.year },
}
