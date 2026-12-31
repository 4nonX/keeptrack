import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'

import { api, messageOf } from '../api'
import { t } from '../language'
import { applyLook, defaultLook, LookContext, readOwn, writeOwn } from '../look'
import type { Look } from '../types'
import { useToast } from './toast'

const saveDelay = 300

/** Applies the look everywhere and saves changes, on the server or on this device. */
export function LookProvider({ children }: { children: ReactNode }) {
  const client = useQueryClient()
  const toast = useToast()
  const saved = useQuery({ queryKey: ['look'], queryFn: () => api<Look>('GET', '/look') })
  const [own, setOwnLook] = useState(readOwn)
  // Changes that are still on their way to the server win over what it says.
  const [draft, setDraft] = useState<Look | null>(null)
  const timer = useRef<number | undefined>(undefined)
  const look = own ?? draft ?? saved.data
  const ready = own !== null || !saved.isPending
  const [plain] = useState(() => new URLSearchParams(location.search).has('plain'))

  useEffect(() => {
    if (!look) return
    applyLook(look, plain)
    const scheme = matchMedia('(prefers-color-scheme: dark)')
    const again = () => applyLook(look, plain)
    scheme.addEventListener('change', again)
    return () => scheme.removeEventListener('change', again)
  }, [look, plain])

  const keepHere = useCallback(
    (next: Look | null) => {
      if (writeOwn(next)) setOwnLook(next)
      else toast(t('This browser does not allow KeepTrack to store settings.'), 'error')
    },
    [toast],
  )

  const change = useCallback(
    (patch: Partial<Look>) => {
      const next = { ...(look ?? defaultLook), ...patch }
      if (own) {
        keepHere(next)
        return
      }
      if (!saved.data) {
        toast(t('Your saved look could not be loaded yet, so nothing was changed.'), 'error')
        return
      }
      setDraft(next)
      window.clearTimeout(timer.current)
      timer.current = window.setTimeout(() => {
        const settle = () => setDraft((now) => (now === next ? null : now))
        api<Look>('PUT', '/look', next).then(
          async (stored) => {
            await client.cancelQueries({ queryKey: ['look'] })
            client.setQueryData(['look'], stored)
            settle()
          },
          (error: unknown) => {
            toast(messageOf(error), 'error')
            settle()
          },
        )
      }, saveDelay)
    },
    [look, own, saved.data, client, toast, keepHere],
  )

  const setOwn = useCallback((on: boolean) => keepHere(on ? (look ?? defaultLook) : null), [keepHere, look])
  const control = useMemo(() => ({ look: look ?? defaultLook, change, own: own !== null, setOwn }), [look, change, own, setOwn])
  if (!ready) return null
  return <LookContext value={control}>{children}</LookContext>
}
