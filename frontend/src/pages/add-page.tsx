import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router'

import { api } from '../api'
import { TitleSearch } from '../components/title-search'
import { useAction, useTitle } from '../hooks'
import type { Item, SearchHit, Status } from '../types'

const linkIn = (text: string) => /https?:\/\/\S+/.exec(text)?.[0] ?? ''

export function AddPage() {
  useTitle('Add')
  const [params] = useSearchParams()
  const navigate = useNavigate()
  // Phones put a shared address in either field.
  const shared = linkIn(params.get('url') ?? '') || linkIn(params.get('text') ?? '') || linkIn(params.get('title') ?? '')
  // The browser's own title is better than what the site shows a server.
  const sharedTitle = linkIn(params.get('title') ?? '') ? '' : (params.get('title') ?? '')
  const seconds = (name: string) => Math.floor(Number(params.get(name))) || 0
  const sharedDetails = { title: sharedTitle, position: seconds('position'), duration: seconds('duration') }
  const [text, setText] = useState(shared || (params.get('q') ?? ''))
  const [query, setQuery] = useState(shared ? '' : (params.get('q') ?? ''))
  const link = linkIn(text)

  const addLink = useAction({
    run: (url: string) => api<{ item: Item; created: boolean }>('POST', '/items', { url, ...(url === shared ? sharedDetails : {}) }),
    onDone: ({ item }) => void navigate(`/item/${item.id}`, { replace: true }),
    done: ({ created }) => (created ? 'Added to your library' : 'Saved to a title you already have'),
  })
  const addTitle = useAction({
    run: ({ hit, status }: { hit: SearchHit; status: Status }) => api<{ item: Item; created: boolean }>('POST', '/items', { provider: hit.provider, id: hit.id, status }),
    onDone: ({ item }) => void navigate(`/item/${item.id}`),
    done: ({ created }) => (created ? 'Added to your library' : 'Already in your library'),
  })

  const sent = useRef(false)
  const { mutate } = addLink
  useEffect(() => {
    if (shared && !sent.current) {
      sent.current = true
      mutate(shared)
    }
  }, [shared, mutate])

  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (link) addLink.mutate(link)
    else setQuery(text.trim())
  }
  return (
    <section className="narrow">
      <h1>Add something to watch or read</h1>
      <form className="add-form" onSubmit={submit}>
        <label htmlFor="add-text">Title or web address</label>
        <div className="joined">
          <input id="add-text" value={text} onChange={(e) => setText(e.target.value)} autoFocus required autoComplete="off" />
          <button type="submit" className="button button-main" disabled={addLink.isPending}>
            {link ? 'Save link' : 'Search'}
          </button>
        </div>
        <p className="muted">
          {addLink.isPending ? 'Reading the page…' : 'Any address works: an episode, a YouTube video, or a page you want to come back to.'}
        </p>
      </form>
      {!link && (
        <TitleSearch
          query={query}
          action={(hit) =>
            hit.known_id ? (
              <Link className="button" to={`/item/${hit.known_id}`}>
                In library
              </Link>
            ) : (
              <span className="hit-actions">
                <button type="button" className="button" disabled={addTitle.isPending} onClick={() => addTitle.mutate({ hit, status: 'planned' })}>
                  {hit.kind === 'book' ? 'Want to read' : 'Plan'}
                </button>
                <button type="button" className="button" disabled={addTitle.isPending} onClick={() => addTitle.mutate({ hit, status: 'watching' })}>
                  {hit.kind === 'book' ? 'Reading' : 'Watching'}
                </button>
              </span>
            )
          }
        />
      )}
    </section>
  )
}
