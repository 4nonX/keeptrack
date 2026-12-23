import { ExternalLink } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router'

import { messageOf } from '../api'
import { Cover } from '../components/cover'
import { ago, nameOf } from '../format'
import { useItems, useSites, useTitle } from '../hooks'
import type { Item, Site } from '../types'

const orders: Record<string, { name: string; compare: (a: Site, b: Site) => number }> = {
  recent: { name: 'Last visited', compare: (a, b) => b.visited_at.localeCompare(a.visited_at) },
  name: { name: 'Name', compare: (a, b) => a.site.localeCompare(b.site) },
  titles: { name: 'Most titles', compare: (a, b) => b.titles - a.titles || a.site.localeCompare(b.site) },
}

/** Every website in the library, with the way to its front page. */
export function SitesPage() {
  useTitle('Sites')
  const sites = useSites()
  const items = useItems()
  const [query, setQuery] = useState('')
  const [order, setOrder] = useState('recent')
  const titles = useMemo(() => {
    const bySite = new Map<string, Item[]>()
    for (const item of items.data ?? []) for (const site of item.sites) bySite.set(site, [...(bySite.get(site) ?? []), item])
    return bySite
  }, [items.data])

  if (sites.isPending) return null
  if (sites.isError) return <p className="problem">{messageOf(sites.error)}</p>
  const shown = sites.data.filter((s) => s.site.includes(query.trim().toLowerCase())).sort(orders[order]!.compare)
  return (
    <div className="narrow">
      <h1>Sites</h1>
      {sites.data.length === 0 ? (
        <p className="muted">
          The sites of your titles appear here. <Link to="/add">Add a title</Link> by its web address, or <Link to="/import">import your tabs</Link>.
        </p>
      ) : (
        <>
          <div className="filters">
            <input type="search" placeholder="Filter by name" aria-label="Filter" value={query} onChange={(e) => setQuery(e.target.value)} />
            <select aria-label="Sort by" value={order} onChange={(e) => setOrder(e.target.value)}>
              {Object.entries(orders).map(([key, o]) => (
                <option key={key} value={key}>
                  {o.name}
                </option>
              ))}
            </select>
          </div>
          {shown.length === 0 && <p className="muted">No site has that name.</p>}
          <ul className="sites">
            {shown.map((s) => (
              <li key={s.site}>
                <div>
                  <a className="site-home" href={s.url} target="_blank" rel="noreferrer">
                    {s.site}
                    <ExternalLink aria-hidden />
                  </a>
                  <p className="muted">
                    <Link to={`/library?site=${encodeURIComponent(s.site)}`}>{s.titles === 1 ? '1 title' : `${s.titles} titles`}</Link>, last visited {ago(s.visited_at)}
                  </p>
                </div>
                <div className="site-covers">
                  {(titles.get(s.site) ?? []).slice(0, 4).map((item) => (
                    <Link key={item.id} to={`/item/${item.id}`} title={nameOf(item)} aria-label={nameOf(item)}>
                      <Cover item={item} />
                    </Link>
                  ))}
                </div>
              </li>
            ))}
          </ul>
        </>
      )}
    </div>
  )
}
