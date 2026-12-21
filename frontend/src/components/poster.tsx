import { Link } from 'react-router'

import { kindNames, statusNames } from '../format'
import type { Item } from '../types'
import { Cover } from './cover'
import { progressText, Ticks } from './progress'

/** A library entry: cover, episode ticks and title. */
export function Poster({ item }: { item: Item }) {
  const progress = progressText(item)
  return (
    <Link className="poster" to={`/item/${item.id}`}>
      <Cover item={item} />
      <Ticks item={item} />
      <span className="poster-title">{item.title}</span>
      <span className="poster-meta">
        {item.status === 'planned' ? [kindNames[item.kind], item.year || ''].filter(Boolean).join(', ') : statusNames[item.status]}
        {progress && item.status !== 'planned' && <span className="nums"> {progress}</span>}
      </span>
    </Link>
  )
}
