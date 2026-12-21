import type { Item } from '../types'

/** The original artwork, or a printed card with the title until there is some. */
export function Cover({ item, className = '' }: { item: Pick<Item, 'cover' | 'title' | 'kind' | 'link_site'>; className?: string }) {
  const wide = item.kind === 'video' || item.kind === 'link'
  return (
    <span className={`cover ${wide ? 'cover-wide' : ''} ${className}`}>
      {item.cover ? (
        <>
          {wide && <img className="cover-fill" src={`/covers/${item.cover}`} alt="" loading="lazy" />}
          <img src={`/covers/${item.cover}`} alt="" loading="lazy" />
        </>
      ) : (
        <span className="cover-blank" data-tone={tone(item.title)}>
          <span className="cover-blank-title">{item.title}</span>
          <span className="cover-blank-site">{item.link_site}</span>
        </span>
      )}
    </span>
  )
}

function tone(title: string): number {
  let sum = 0
  for (const char of title) sum = (sum * 31 + (char.codePointAt(0) ?? 0)) % 9973
  return sum % 5
}
