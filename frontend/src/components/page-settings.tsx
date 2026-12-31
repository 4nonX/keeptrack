import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Pencil, Trash2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'

import { api, messageOf } from '../api'
import { usePages } from '../hooks'
import { t } from '../language'
import { entryOf } from '../menu'
import type { Page } from '../types'
import { Dialog } from './dialog'
import { useToast } from './toast'

/** Changes the pages. Changes run one after the other, and only the last answer counts. */
function usePageChange() {
  const client = useQueryClient()
  const toast = useToast()
  return useMutation({
    mutationKey: ['pages'],
    scope: { id: 'pages' },
    mutationFn: ({ method, path = '', body }: { method: string; path?: string; body?: object }) => api<Page[]>(method, `/pages${path}`, body),
    onSuccess: async (pages) => {
      if (client.isMutating({ mutationKey: ['pages'] }) > 1) return
      await client.cancelQueries({ queryKey: ['pages'] })
      client.setQueryData(['pages'], pages)
      void client.invalidateQueries({ queryKey: ['items'] })
    },
    onError: (error) => {
      toast(messageOf(error), 'error')
      void client.invalidateQueries({ queryKey: ['pages'] })
    },
  })
}

/** Where the person makes pages of their own and puts all pages in order. */
export function PageSettings() {
  const client = useQueryClient()
  const pages = usePages()
  const change = usePageChange()
  const [name, setName] = useState('')
  const [renaming, setRenaming] = useState<Page | null>(null)
  const [deleting, setDeleting] = useState<Page | null>(null)
  const list = pages.data ?? []

  const move = (from: number, by: number) => {
    const next = [...list]
    const [page] = next.splice(from, 1)
    if (page) next.splice(from + by, 0, page)
    client.setQueryData(['pages'], next)
    change.mutate({ method: 'PUT', body: { order: next.map((p) => p.id) } })
  }
  const add = (event: FormEvent) => {
    event.preventDefault()
    change.mutate({ method: 'POST', body: { name } }, { onSuccess: () => setName('') })
  }
  return (
    <section id="pages">
      <h2>{t('Pages')}</h2>
      <p>{t('Make pages of your own for bookmarks or anything else, and put all pages in the order you like. Whatever has the name of a page as a tag is on that page.')}</p>
      {pages.isError && <p className="problem">{messageOf(pages.error)}</p>}
      <ul className="order">
        {list.map((page, index) => {
          const title = entryOf(page).name
          return (
            <li key={page.id}>
              <span>{title}</span>
              {page.name && (
                <>
                  <button type="button" className="icon-button" aria-label={t('Rename {name}', { name: title })} onClick={() => setRenaming(page)}>
                    <Pencil aria-hidden />
                  </button>
                  <button type="button" className="icon-button" aria-label={t('Delete {name}', { name: title })} onClick={() => setDeleting(page)}>
                    <Trash2 aria-hidden />
                  </button>
                </>
              )}
              <button type="button" className="icon-button" aria-label={t('Move {name} up', { name: title })} disabled={index === 0} onClick={() => move(index, -1)}>
                <ArrowUp aria-hidden />
              </button>
              <button type="button" className="icon-button" aria-label={t('Move {name} down', { name: title })} disabled={index === list.length - 1} onClick={() => move(index, 1)}>
                <ArrowDown aria-hidden />
              </button>
            </li>
          )
        })}
      </ul>
      <form className="joined" onSubmit={add}>
        <input aria-label={t('Name of the new page')} placeholder={t('Name, such as Recipes')} required maxLength={40} value={name} onChange={(e) => setName(e.target.value)} />
        <button type="submit" className="button" disabled={change.isPending}>
          {t('Add page')}
        </button>
      </form>

      {renaming && (
        <Dialog title={t('Rename page')} onClose={() => setRenaming(null)}>
          <form
            className="fields"
            onSubmit={(e) => {
              e.preventDefault()
              change.mutate({ method: 'PATCH', path: `/${renaming.id}`, body: { name: String(new FormData(e.currentTarget).get('name')) } }, { onSuccess: () => setRenaming(null) })
            }}
          >
            <label>
              {t('Name')}
              <input name="name" defaultValue={renaming.name} required maxLength={40} />
            </label>
            <button type="submit" className="button button-main" disabled={change.isPending}>
              {t('Save')}
            </button>
          </form>
        </Dialog>
      )}
      {deleting && (
        <Dialog title={t('Delete the page “{name}”?', { name: deleting.name ?? '' })} onClose={() => setDeleting(null)}>
          <p>{t('What is on it stays in your library and keeps the tag “{name}”. A new page with that name shows it again.', { name: deleting.name ?? '' })}</p>
          <div className="dialog-actions">
            <button type="button" className="button" onClick={() => setDeleting(null)}>
              {t('Cancel')}
            </button>
            <button type="button" className="button button-danger" disabled={change.isPending} onClick={() => change.mutate({ method: 'DELETE', path: `/${deleting.id}` }, { onSuccess: () => setDeleting(null) })}>
              {t('Delete page')}
            </button>
          </div>
        </Dialog>
      )}
    </section>
  )
}
