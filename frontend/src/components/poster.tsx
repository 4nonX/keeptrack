import { Link } from 'react-router'

import { kindNames, nameOf, statusName } from '../format'
import { useLook } from '../look'
import type { Item } from '../types'
import { Cover } from './cover'
import { progressText, Ticks } from './progress'

/** Library entries as covers or as a list, whichever the person prefers. */
export function Entries({ items }: { items: Item[] }) {
  const { view } = useLook().look
  return (
    <div className={view === 'list' ? 'rows' : 'grid'}>
      {items.map((item) => (view === 'list' ? <Row key={item.id} item={item} /> : <Poster key={item.id} item={item} />))}
    </div>
  )
}

function Meta({ item }: { item: Item }) {
  const progress = progressText(item)
  return (
    <span className="poster-meta">
      {item.status === 'planned' ? [kindNames[item.kind], item.year || ''].filter(Boolean).join(', ') : statusName(item, item.status)}
      {progress && item.status !== 'planned' && <span className="nums"> {progress}</span>}
    </span>
  )
}

/** A library entry: cover, episode ticks and title. */
function Poster({ item }: { item: Item }) {
  const { captions } = useLook().look
  return (
    <Link className="poster" to={`/item/${item.id}`} title={captions === 'none' ? nameOf(item) : undefined}>
      <Cover item={item} />
      <Ticks item={item} />
      <span className={captions === 'none' ? 'visually-hidden' : 'poster-title'}>{nameOf(item)}</span>
      {captions === 'full' && <Meta item={item} />}
    </Link>
  )
}

function Row({ item }: { item: Item }) {
  return (
    <Link className="row-item" to={`/item/${item.id}`}>
      <Cover item={item} />
      <span>
        <span className="poster-title">{nameOf(item)}</span>
        <Meta item={item} />
      </span>
      <Ticks item={item} />
    </Link>
  )
}
