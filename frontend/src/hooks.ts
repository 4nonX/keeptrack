import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'

import { api, messageOf } from './api'
import { useToast } from './components/toast'
import type { Detail, Item, Page, ServerStatus, Site } from './types'

export const useStatus = () => useQuery({ queryKey: ['status'], queryFn: () => api<ServerStatus>('GET', '/status') })
export const useItems = () => useQuery({ queryKey: ['items'], queryFn: () => api<Item[]>('GET', '/items') })
export const useSites = () => useQuery({ queryKey: ['sites'], queryFn: () => api<Site[]>('GET', '/sites') })
export const usePages = () => useQuery({ queryKey: ['pages'], queryFn: () => api<Page[]>('GET', '/pages') })
export const useItem = (id: string) => useQuery({ queryKey: ['item', id], queryFn: () => api<Detail>('GET', `/items/${id}`) })

/** Keeps this device in step with changes made on the others. */
export function useLiveUpdates() {
  const client = useQueryClient()
  useEffect(() => {
    let timer: number | undefined
    const refresh = () => {
      // Imports change many items at once, so reloads are grouped.
      timer ??= window.setTimeout(() => {
        timer = undefined
        void client.invalidateQueries({ queryKey: ['items'] })
        void client.invalidateQueries({ queryKey: ['item'] })
        void client.invalidateQueries({ queryKey: ['sites'] })
        void client.invalidateQueries({ queryKey: ['look'] })
        void client.invalidateQueries({ queryKey: ['pages'] })
        void client.invalidateQueries({ queryKey: ['connections'] })
      }, 300)
    }
    const source = new EventSource('/api/v1/events')
    source.onmessage = refresh
    // A reconnect may have missed changes.
    source.onopen = refresh
    return () => {
      source.close()
      window.clearTimeout(timer)
    }
  }, [client])
}

interface ActionOptions<V, R> {
  run: (input: V) => Promise<R>
  onDone?: (result: R, input: V) => void
  /** What to say when it worked, for changes that don't show by themselves. */
  done?: string | ((result: R, input: V) => string)
  /** The page shows the failure in place, where it stays. */
  quiet?: boolean
}

/** Runs a change, reloads the library, and reports failures. */
export function useAction<V = void, R = unknown>({ run, onDone, done, quiet }: ActionOptions<V, R>) {
  const client = useQueryClient()
  const toast = useToast()
  return useMutation({
    mutationFn: run,
    onSuccess: (result, input) => {
      if (done) toast(typeof done === 'function' ? done(result, input) : done)
      onDone?.(result, input)
      void client.invalidateQueries({ queryKey: ['items'] })
      void client.invalidateQueries({ queryKey: ['item'] })
      void client.invalidateQueries({ queryKey: ['sites'] })
      void client.invalidateQueries({ queryKey: ['connections'] })
    },
    onError: (error) => {
      if (!quiet) toast(messageOf(error), 'error')
    },
  })
}

export function useTitle(title: string) {
  useEffect(() => {
    document.title = title ? `${title} · KeepTrack` : 'KeepTrack'
  }, [title])
}
