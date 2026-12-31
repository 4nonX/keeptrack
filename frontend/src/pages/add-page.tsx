import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useNavigate, useSearchParams } from 'react-router'

import { api } from '../api'
import { TitleSearch } from '../components/title-search'
import { Button, ButtonLink } from '../components/ui/button'
import { FieldLabel } from '../components/ui/field'
import { Actions } from '../components/ui/layout'
import { useAction, usePages, useTitle } from '../hooks'
import { t } from '../language'
import type { Item, SearchHit, Status } from '../types'

const linkIn = (text: string) => /https?:\/\/\S+/.exec(text)?.[0] ?? ''

export function AddPage() {
  useTitle(t('Add'))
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
  const pages = usePages()
  const page = pages.data?.find((p) => p.name && p.id === params.get('page'))
  const extra = page ? { tags: [page.name] } : {}
  const show = (item: Item, replace: boolean) => void navigate(page ? `/page/${page.id}` : `/item/${item.id}`, { replace })

  const addLink = useAction({
    run: (url: string) => api<{ item: Item; created: boolean }>('POST', '/items', { url, ...(url === shared ? sharedDetails : {}), ...extra }),
    onDone: ({ item }) => show(item, true),
    done: ({ created }) => (page ? t('Added to {name}', { name: page.name ?? '' }) : created ? t('Added to your library') : t('Saved to a title you already have')),
  })
  const addTitle = useAction({
    run: ({ hit, status }: { hit: SearchHit; status: Status }) => api<{ item: Item; created: boolean }>('POST', '/items', { provider: hit.provider, id: hit.id, status, ...extra }),
    onDone: ({ item }) => show(item, false),
    done: ({ created }) => (page ? t('Added to {name}', { name: page.name ?? '' }) : created ? t('Added to your library') : t('Already in your library')),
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
      <h1>{page ? t('Add to {name}', { name: page.name ?? '' }) : t('Add something to watch or read')}</h1>
      <form className="fields" onSubmit={submit}>
        <FieldLabel htmlFor="add-text">{t('Title or web address')}</FieldLabel>
        <div className="joined">
          <input id="add-text" value={text} onChange={(e) => setText(e.target.value)} autoFocus required autoComplete="off" />
          <Button variant="main" type="submit" disabled={addLink.isPending}>
            {link ? t('Save link') : t('Search')}
          </Button>
        </div>
        <p className="muted">{addLink.isPending ? t('Reading the page…') : t('Any address works: an episode, a YouTube video, or a page you want to come back to.')}</p>
      </form>
      {!link && (
        <TitleSearch
          query={query}
          action={(hit) =>
            hit.known_id && page ? (
              <Button disabled={addTitle.isPending} onClick={() => addTitle.mutate({ hit, status: 'planned' })}>
                {t('In library, put on this page')}
              </Button>
            ) : hit.known_id ? (
              <ButtonLink to={`/item/${hit.known_id}`}>{t('In library')}</ButtonLink>
            ) : (
              <Actions>
                <Button disabled={addTitle.isPending} onClick={() => addTitle.mutate({ hit, status: 'planned' })}>
                  {hit.kind === 'book' ? t('Want to read') : t('Plan')}
                </Button>
                <Button disabled={addTitle.isPending} onClick={() => addTitle.mutate({ hit, status: 'watching' })}>
                  {hit.kind === 'book' ? t('Reading') : t('Watching')}
                </Button>
              </Actions>
            )
          }
        />
      )}
    </section>
  )
}
