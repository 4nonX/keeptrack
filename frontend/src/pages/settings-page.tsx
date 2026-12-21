import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState, type FormEvent } from 'react'

import { api, messageOf } from '../api'
import { useToast } from '../components/toast'
import { ago, onDate } from '../format'
import { useAction, useTitle } from '../hooks'
import type { ImportSummary, SiteRule, Token } from '../types'

export function SettingsPage({ version }: { version: string }) {
  useTitle('Settings')
  const client = useQueryClient()
  useEffect(() => {
    document.getElementById(location.hash.slice(1))?.scrollIntoView()
  }, [])
  const signOut = useAction({ run: () => api('POST', '/logout'), onDone: () => void client.resetQueries() })
  return (
    <div className="narrow">
      <h1>Settings</h1>
      <Extension />
      <TaughtSites />
      <Backup />
      <Password />
      <section>
        <h2>This device</h2>
        <button type="button" className="button" onClick={() => signOut.mutate()}>
          Sign out
        </button>
      </section>
      <p className="muted credits">
        KeepTrack {version}. Anime details come from <a href="https://anilist.co">AniList</a>, TV details from <a href="https://www.tvmaze.com">TVmaze</a> under CC BY-SA, films from
        Cinemeta or <a href="https://www.themoviedb.org">TMDB</a>. This product uses the TMDB API but is not endorsed or certified by TMDB.
      </p>
    </div>
  )
}

function Extension() {
  const client = useQueryClient()
  const toast = useToast()
  const tokens = useQuery({ queryKey: ['tokens'], queryFn: () => api<Token[]>('GET', '/tokens') })
  const [code, setCode] = useState('')
  const [name, setName] = useState('')
  const reload = () => void client.invalidateQueries({ queryKey: ['tokens'] })
  const create = useAction({
    run: () => api<{ token: string }>('POST', '/tokens', { name }),
    onDone: ({ token }) => {
      setCode(`${location.origin}/#keeptrack=${token}`)
      setName('')
      reload()
    },
  })
  const remove = useAction({ run: (id: string) => api('DELETE', `/tokens/${id}`), onDone: reload, done: 'Disconnected' })
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(code)
      toast('Copied')
    } catch {
      toast('Copying is blocked on plain http addresses. Select the code and copy it by hand.', 'error')
    }
  }
  return (
    <section id="extension">
      <h2>Browser extension</h2>
      <p>It saves open tabs and follows your progress on any site you choose, whichever account you use there.</p>
      <ol className="steps">
        <li>
          <a href="/keeptrack-extension.zip" download>
            Download the extension
          </a>{' '}
          and unpack it into a folder that you keep.
        </li>
        <li>
          In Chrome, Edge, Brave or Vivaldi, open <code>chrome://extensions</code>, turn on Developer mode, choose “Load unpacked” and pick that folder. In Firefox, open{' '}
          <code>about:debugging#/runtime/this-firefox</code>, choose “Load Temporary Add-on” and pick its <code>manifest.json</code>. Firefox forgets it on restart unless the extension is signed.
        </li>
        <li>Create a connection code and paste it into the extension.</li>
      </ol>
      <form
        className="joined"
        onSubmit={(e) => {
          e.preventDefault()
          create.mutate()
        }}
      >
        <input aria-label="Name for this browser" placeholder="Name, such as Laptop" value={name} onChange={(e) => setName(e.target.value)} />
        <button type="submit" className="button button-main" disabled={create.isPending}>
          Create code
        </button>
      </form>
      {code && (
        <div className="notice">
          <p>Paste this into the extension. It is shown only once, and it gives access to your library, so keep it private.</p>
          <div className="joined">
            <input readOnly aria-label="Connection code" value={code} onFocus={(e) => e.target.select()} />
            <button type="button" className="button" onClick={() => void copy()}>
              Copy
            </button>
          </div>
        </div>
      )}
      {tokens.isError && <p className="problem">{messageOf(tokens.error)}</p>}
      <ul className="links">
        {(tokens.data ?? []).map((t) => (
          <li key={t.id}>
            <strong>{t.name}</strong>
            <span className="muted">{t.last_used_at ? `last used ${ago(t.last_used_at)}` : `created ${onDate(t.created_at)}, not used yet`}</span>
            <button type="button" className="button" onClick={() => remove.mutate(t.id)}>
              Disconnect
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
}

function TaughtSites() {
  const client = useQueryClient()
  const rules = useQuery({ queryKey: ['site-rules'], queryFn: () => api<SiteRule[]>('GET', '/site-rules') })
  const forget = useAction({
    run: (site: string) => api('DELETE', `/site-rules/${encodeURIComponent(site)}`),
    onDone: () => void client.invalidateQueries({ queryKey: ['site-rules'] }),
  })
  if (!rules.data?.length) return null
  return (
    <section>
      <h2>Sites you taught</h2>
      <p className="muted">On these sites you pointed out where the title or episode is shown.</p>
      <ul className="links">
        {rules.data.map((r) => (
          <li key={r.site}>
            <strong>{r.site}</strong>
            <span />
            <button type="button" className="button" onClick={() => forget.mutate(r.site)}>
              Forget
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
}

function Backup() {
  const restore = useAction({ run: async (file: File) => api<ImportSummary>('POST', '/restore', file) })
  return (
    <section>
      <h2>Backup</h2>
      <p className="muted">The file holds your whole library. Restoring adds what is missing and leaves existing items alone.</p>
      <div className="row">
        <a className="button" href="/api/v1/export" download>
          Download backup
        </a>
        <label className="button file-button">
          {restore.isPending ? 'Restoring…' : 'Restore a backup'}
          <input
            type="file"
            accept=".json"
            disabled={restore.isPending}
            onChange={(e) => {
              const file = e.target.files?.[0]
              e.target.value = ''
              if (file) restore.mutate(file)
            }}
          />
        </label>
      </div>
      {restore.data && (
        <p className="notice" role="status">
          {restore.data.added} items restored, {restore.data.skipped} were already here.
        </p>
      )}
    </section>
  )
}

function Password() {
  const change = useAction({ run: (input: { current: string; new: string }) => api('POST', '/password', input), done: 'Password changed. Other devices are signed out.' })
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const form = event.currentTarget
    const data = new FormData(form)
    change.mutate({ current: String(data.get('current')), new: String(data.get('new')) }, { onSuccess: () => form.reset() })
  }
  return (
    <section>
      <h2>Password</h2>
      <form className="fields" onSubmit={submit}>
        <label>
          Current password
          <input name="current" type="password" autoComplete="current-password" required />
        </label>
        <label>
          New password
          <input name="new" type="password" autoComplete="new-password" minLength={8} required />
        </label>
        <button type="submit" className="button" disabled={change.isPending}>
          Change password
        </button>
      </form>
    </section>
  )
}
