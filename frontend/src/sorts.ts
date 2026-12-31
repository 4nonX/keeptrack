import { locale, t } from './language'
import type { Item } from './types'

export const sorts: Record<string, { name: string; compare: (a: Item, b: Item) => number }> = {
  recent: { name: t('Recent activity'), compare: () => 0 }, // the server's order
  added: { name: t('Newest first'), compare: (a, b) => b.created_at.localeCompare(a.created_at) },
  title: { name: t('Title'), compare: (a, b) => a.title.localeCompare(b.title, locale, { numeric: true }) },
  rating: { name: t('Your rating'), compare: (a, b) => (b.rating ?? 0) - (a.rating ?? 0) },
  score: { name: t('Public score'), compare: (a, b) => b.score - a.score },
  year: { name: t('Year'), compare: (a, b) => b.year - a.year },
}
