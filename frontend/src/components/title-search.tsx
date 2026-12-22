import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'

import { api, messageOf } from '../api'
import { kindNames, kindPlurals } from '../format'
import type { Kind, SearchHit } from '../types'

interface Props {
  query: string
  kind?: Kind | undefined
  action: (hit: SearchHit) => ReactNode
}

/** Results from the anime, TV, movie and book databases. */
export function TitleSearch({ query, kind, action }: Props) {
  const search = useQuery({
    queryKey: ['search', query, kind ?? ''],
    queryFn: () => api<{ results: SearchHit[]; failed: Kind[] }>('GET', `/search?q=${encodeURIComponent(query)}${kind ? `&kind=${kind}` : ''}`),
    enabled: query.length > 1,
    staleTime: 5 * 60_000,
  })
  if (query.length < 2) return null
  if (search.isPending) return <p className="muted">Searching…</p>
  if (search.isError) return <p className="problem">{messageOf(search.error)}</p>
  const { results, failed } = search.data
  return (
    <>
      {failed.length > 0 && (
        <p className="problem">
          The {failed.map((k) => kindPlurals[k].toLowerCase()).join(' and ')} database did not answer, so those results are missing. Try again in a minute.
        </p>
      )}
      {results.length === 0 && failed.length === 0 && <p className="muted">Nothing found for “{query}”. Try the original title or fewer words.</p>}
      <ul className="hits">
        {results.map((hit) => (
          <li key={`${hit.provider}/${hit.id}`}>
            <span className="hit-text">
              <strong>{hit.title}</strong>
              <span className="muted">
                {[kindNames[hit.kind], hit.year || '', hit.total_episodes ? `${hit.total_episodes} ${hit.kind === 'book' ? 'pages' : 'episodes'}` : ''].filter(Boolean).join(', ')}
                {hit.original_title && hit.original_title !== hit.title && <span className="hit-original">{hit.original_title}</span>}
              </span>
            </span>
            {action(hit)}
          </li>
        ))}
      </ul>
    </>
  )
}
