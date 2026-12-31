import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Link } from 'react-router'

import { api, messageOf } from '../api'
import { Outcome } from '../components/outcome'
import { Words } from '../components/words'
import { ago } from '../format'
import { useAction, useTitle } from '../hooks'
import { said, t } from '../language'
import type { ServerStatus, Token } from '../types'

/** What the extension and this page say to each other. */
type Message = { keeptrack: 'page' } | { keeptrack: 'extension' } | { keeptrack: 'code'; code: string } | { keeptrack: 'answer'; ok: boolean; error: string } | { keeptrack: 'options' }

const tell = (message: Message) => window.postMessage(message, location.origin)

function onMessage(listen: (message: Message) => void) {
  const handle = ({ source, origin, data }: MessageEvent<Partial<Message> | null>) => {
    if (source === window && origin === location.origin && data?.keeptrack) listen(data as Message)
  }
  window.addEventListener('message', handle)
  return () => window.removeEventListener('message', handle)
}

/** Gives the extension its code, and waits until it has tried it. */
const handOver = (token: string) =>
  new Promise<void>((resolve, reject) => {
    const stop = onMessage((message) => {
      if (message.keeptrack !== 'answer') return
      finish()
      if (message.ok) resolve()
      else reject(new Error(said(message.error)))
    })
    const timer = window.setTimeout(() => {
      finish()
      reject(new Error(t('The extension did not answer. Choose “Connect” in it again.')))
    }, 20_000)
    const finish = () => {
      stop()
      window.clearTimeout(timer)
    }
    tell({ keeptrack: 'code', code: `${location.origin}/#keeptrack=${token}` })
  })

/** A first guess, which the person can change. Vivaldi, Helium and others call themselves Chrome. */
function guessName(taken: string[]) {
  const agent = navigator.userAgent
  const browser = /Edg/.test(agent) ? 'Edge' : /Firefox/.test(agent) ? 'Firefox' : /Chrome/.test(agent) ? 'Chrome' : t('Browser')
  const system = /Android/.test(agent) ? 'Android' : /Windows/.test(agent) ? 'Windows' : /Mac OS/.test(agent) ? 'Mac' : /Linux/.test(agent) ? 'Linux' : ''
  const name = system ? t('{browser} on {system}', { browser, system }) : browser
  for (let n = 1; ; n++) {
    const next = n === 1 ? name : `${name} ${n}`
    if (!taken.includes(next)) return next
  }
}

/** Where "Connect" in the extension leads. One click here connects it. */
export function ConnectBrowserPage({ status }: { status: ServerStatus }) {
  useTitle(t('Connect this browser'))
  const client = useQueryClient()
  const tokens = useQuery({ queryKey: ['tokens'], queryFn: () => api<Token[]>('GET', '/tokens') })
  const [there, setThere] = useState(false)
  const [waited, setWaited] = useState(false)
  const [typed, setTyped] = useState<string | null>(null)
  useEffect(() => {
    const stop = onMessage((message) => {
      if (message.keeptrack === 'extension') setThere(true)
    })
    tell({ keeptrack: 'page' })
    const timer = window.setTimeout(() => setWaited(true), 2000)
    return () => {
      stop()
      window.clearTimeout(timer)
    }
  }, [])
  const name = typed ?? guessName((tokens.data ?? []).map((token) => token.name))
  const allow = useAction({
    run: async (known: Token | null) => {
      if (known) {
        const { token } = await api<{ token: string }>('GET', `/tokens/${known.id}`)
        await handOver(token)
        return known.name
      }
      const { id, token } = await api<{ id: string; token: string }>('POST', '/tokens', { name })
      try {
        await handOver(token)
      } catch (error) {
        await api('DELETE', `/tokens/${id}`).catch(() => undefined) // nobody has this code
        throw error
      }
      return name.trim() || t('Browser')
    },
    onDone: () => void client.invalidateQueries({ queryKey: ['tokens'] }),
    quiet: true,
  })

  if (allow.isSuccess)
    return (
      <div className="narrow">
        <h1>{t('This browser is connected')}</h1>
        <section>
          <p>{t('Settings lists it as “{name}”.', { name: allow.data })}</p>
          <p>{t('To save your place in videos, the extension also needs access to the sites you watch on. Allow them in its options, all at once or one by one.')}</p>
          <div className="row">
            <button type="button" className="button button-main" onClick={() => tell({ keeptrack: 'options' })}>
              {t('Open the extension’s options')}
            </button>
            <Link className="button" to="/">
              {t('Go to my library')}
            </Link>
          </div>
        </section>
      </div>
    )
  if (!there)
    return (
      <section className="narrow">
        <h1>{t('Connect this browser')}</h1>
        {waited ? (
          <p>
            <Words
              text="The extension did not open this page. Open KeepTrack from this browser’s toolbar or menu and choose “Connect”. If it isn’t there, <0>install it first</0>."
              tags={[<Link to="/settings#extension" />]}
            />
          </p>
        ) : (
          <p className="muted">{t('One moment…')}</p>
        )}
      </section>
    )
  return (
    <div className="narrow">
      <h1>{t('Connect this browser')}</h1>
      <section>
        <p>
          <Words
            text="The KeepTrack extension in this browser gets access to the library of <0>{name}</0>. You can disconnect it in Settings at any time."
            tags={[<strong />]}
            values={{ name: status.username ?? '' }}
          />
        </p>
        <p>{t('Name it, so that you recognise it there:')}</p>
        <form
          className="joined"
          onSubmit={(e) => {
            e.preventDefault()
            allow.mutate(null)
          }}
        >
          <input aria-label={t('Name for this browser')} value={name} maxLength={100} onChange={(e) => setTyped(e.target.value)} />
          <button type="submit" className="button button-main" disabled={allow.isPending || tokens.isPending}>
            {t('Allow')}
          </button>
        </form>
        <Outcome action={allow} busy={t('Connecting.')} />
        {tokens.isError && <p className="problem">{messageOf(tokens.error)}</p>}
      </section>
      {tokens.data && tokens.data.length > 0 && (
        <section>
          <h2>{t('Was it connected before?')}</h2>
          <p>{t('Then choose it here, and it keeps its place in the list.')}</p>
          <ul className="links browsers">
            {tokens.data.map((token) => (
              <li key={token.id}>
                <strong>{token.name}</strong>
                <span className="muted">{token.last_used_at ? t('last used {when}', { when: ago(token.last_used_at) }) : t('not used yet')}</span>
                <button type="button" className="button" aria-label={t('This is {name}', { name: token.name })} disabled={allow.isPending} onClick={() => allow.mutate(token)}>
                  {t('This one')}
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}
