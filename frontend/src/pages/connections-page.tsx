import { useQuery } from '@tanstack/react-query'
import { ExternalLink, RefreshCw } from 'lucide-react'
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Link, useNavigate } from 'react-router'

import { api, messageOf } from '../api'
import { Outcome } from '../components/outcome'
import { ago } from '../format'
import { useAction, useTitle } from '../hooks'
import type { Connection, Handoff } from '../types'

const redirect = `${location.origin}/connect/myanimelist`

interface AccountService {
  id: string
  name: string
  covers: string
  /** Where the person registers an app of their own, and what to enter there. */
  appPage: string
  steps: ReactNode
  secret: 'required' | 'optional' | 'none'
  note?: ReactNode
}

const accounts: AccountService[] = [
  {
    id: 'anilist',
    name: 'AniList',
    covers: 'Anime',
    appPage: 'https://anilist.co/settings/developer',
    steps: (
      <>
        Create a client with any name and this redirect address: <code>https://anilist.co/api/v2/oauth/pin</code>
      </>
    ),
    secret: 'none',
  },
  {
    id: 'myanimelist',
    name: 'MyAnimeList',
    covers: 'Anime',
    appPage: 'https://myanimelist.net/apiconfig',
    steps: (
      <>
        Create an ID with the app type “web” and this redirect address: <code>{redirect}</code>
      </>
    ),
    secret: 'optional',
  },
  {
    id: 'trakt',
    name: 'Trakt',
    covers: 'Films and TV',
    appPage: 'https://trakt.tv/oauth/applications',
    steps: (
      <>
        Create an app with any name and this redirect address: <code>urn:ietf:wg:oauth:2.0:oob</code>
      </>
    ),
    secret: 'required',
    note: 'This is also the way to Moviebase, which other apps can’t connect to directly. Turn on Trakt in Moviebase’s settings too, and both stay in step through it.',
  },
  {
    id: 'simkl',
    name: 'Simkl',
    covers: 'Films, TV and anime',
    appPage: 'https://simkl.com/settings/developer/',
    steps: 'Create an app for AUTH V2 that signs in with a device code.',
    secret: 'optional',
  },
]

const profiles = [
  { id: 'letterboxd', name: 'Letterboxd', covers: 'Films', field: 'User name or profile address', placeholder: 'https://letterboxd.com/you', gets: 'It brings in the films you log. ' },
  { id: 'goodreads', name: 'Goodreads', covers: 'Books', field: 'Address of your profile', placeholder: 'https://www.goodreads.com/user/show/123-you', gets: 'It brings in title, author, cover and stars of the books you read, are reading and want to read, up to 100 each. Goodreads shows other apps no reading dates or reviews. ' },
]

export function ConnectionsPage() {
  useTitle('Connected services')
  const connections = useQuery({
    queryKey: ['connections'],
    queryFn: () => api<Connection[]>('GET', '/connections'),
    // A login runs out by itself, which the server does not announce.
    refetchInterval: (query) => (query.state.data?.some((c) => c.state === 'pending') ? 60_000 : false),
  })
  if (connections.isPending) return null
  if (connections.isError) return <p className="problem">{messageOf(connections.error)}</p>
  const of = (id: string) => connections.data.find((c) => c.service === id)
  return (
    <div className="narrow">
      <h1>Connected services</h1>
      <section>
        <p>
          KeepTrack checks these every half hour. If a title moved on in both places, the further progress wins. Nothing is ever deleted, neither here nor there. To bring in a whole list once, <Link to="/import">import a file</Link>.
        </p>
      </section>
      {accounts.map((service) => (
        <AccountSection key={service.id} service={service} connection={of(service.id)} />
      ))}
      {profiles.map((service) => (
        <ProfileSection key={service.id} service={service} connection={of(service.id)} />
      ))}
    </div>
  )
}

function Head({ name, covers }: { name: string; covers: string }) {
  return (
    <header className="section-head">
      <h2>{name}</h2>
      <span className="muted">{covers}</span>
    </header>
  )
}

function AccountSection({ service, connection }: { service: AccountService; connection: Connection | undefined }) {
  const [open, setOpen] = useState(false)
  if (connection?.state === 'active')
    return (
      <section aria-label={service.name}>
        <Head {...service} />
        <Active connection={connection} pushText="Send my progress and ratings from here" />
        {service.note && <p className="muted">{service.note}</p>}
      </section>
    )
  return (
    <section aria-label={service.name}>
      <Head {...service} />
      {connection?.last_error && <p className="problem">{connection.last_error}</p>}
      {connection?.state === 'pending' ? (
        <Login service={service} connection={connection} />
      ) : open || connection ? (
        <Setup service={service} connection={connection} onCancel={() => setOpen(false)} />
      ) : (
        <>
          {service.note && <p className="muted">{service.note}</p>}
          <button type="button" className="button" onClick={() => setOpen(true)}>
            Connect {service.name}
          </button>
        </>
      )}
    </section>
  )
}

/** Step one: the person's own app, which every one of these services asks for. */
function Setup({ service, connection, onCancel }: { service: AccountService; connection: Connection | undefined; onCancel: () => void }) {
  const start = useAction({ run: (input: object) => api('POST', `/connections/${service.id}`, input), quiet: true })
  const remove = useAction({ run: () => api('DELETE', `/connections/${service.id}`), onDone: onCancel })
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    start.mutate({ client_id: String(form.get('id')), client_secret: String(form.get('secret') ?? ''), push: form.has('push'), origin: location.origin })
  }
  return (
    <>
      <p>{service.name} only lets registered apps in, and your KeepTrack is an app of your own. Registering it is free and done once.</p>
      <ol className="steps">
        <li>
          Open{' '}
          <a href={service.appPage} target="_blank" rel="noreferrer">
            {service.appPage.replace(/^https:\/\/|\/$/g, '')}
          </a>
          .
        </li>
        <li>{service.steps}</li>
        <li>Copy what it shows into these fields.</li>
      </ol>
      <form className="fields" onSubmit={submit}>
        <label>
          Client ID
          <input name="id" required autoComplete="off" defaultValue={connection?.client_id ?? ''} />
        </label>
        {service.secret !== 'none' && (
          <label>
            {service.secret === 'required' ? 'Client secret' : 'Client secret, if it shows one'}
            <input
              name="secret"
              type="password"
              autoComplete="off"
              required={service.secret === 'required' && !connection}
              placeholder={connection?.client_id ? 'Saved. Leave empty to keep it.' : ''}
            />
          </label>
        )}
        <label className="check">
          <input name="push" type="checkbox" defaultChecked={connection?.push ?? true} />
          <span>Also send my progress and ratings from here to {service.name}</span>
        </label>
        <div className="row">
          <button type="submit" className="button button-main" disabled={start.isPending}>
            Continue
          </button>
          <button type="button" className="button" onClick={() => (connection ? remove.mutate() : onCancel())}>
            {connection ? 'Remove' : 'Cancel'}
          </button>
        </div>
        <Outcome action={start} busy={`Asking ${service.name} whether it accepts your app.`} />
      </form>
    </>
  )
}

/** Step two: approval on the service's own page. */
function Login({ service, connection }: { service: AccountService; connection: Connection }) {
  const [answer, setAnswer] = useState('')
  const finish = useAction({ run: () => api('POST', `/connections/${service.id}/finish`, { answer }), done: `${service.name} is connected`, quiet: true })
  const cancel = useAction({ run: () => api('DELETE', `/connections/${service.id}`) })
  const byCode = connection.user_code !== ''
  return (
    <>
      {byCode ? (
        <p>
          Enter this code on {service.name}: <strong className="user-code">{connection.user_code}</strong>
        </p>
      ) : (
        <p>Approve KeepTrack on {service.name}.</p>
      )}
      <div className="row">
        <a className="button button-main" href={connection.open_url} target="_blank" rel="noreferrer">
          <ExternalLink aria-hidden /> Open {service.name}
        </a>
        <button type="button" className="button" onClick={() => cancel.mutate()}>
          Cancel
        </button>
      </div>
      {byCode ? (
        <p className="muted" role="status">
          Waiting for your approval. This page notices it by itself.
        </p>
      ) : (
        <>
          <p className="muted">
            {service.id === 'anilist'
              ? 'AniList then shows a long token. Paste it here. If it shows an error after you signed in, the client ID or the redirect address of your client is wrong: choose Cancel and check both.'
              : 'You are then sent back to KeepTrack and it is done. If that page does not open, paste its address here.'}
          </p>
          <form
            className="joined"
            onSubmit={(e) => {
              e.preventDefault()
              finish.mutate()
            }}
          >
            <input aria-label={service.id === 'anilist' ? 'Token' : 'Address'} required autoComplete="off" value={answer} onChange={(e) => setAnswer(e.target.value)} />
            <button type="submit" className="button" disabled={finish.isPending}>
              Finish
            </button>
          </form>
          <Outcome action={finish} />
        </>
      )}
    </>
  )
}

const counted = (n: number, what: string) => `${n} ${n === 1 ? 'title' : 'titles'} ${what}`

function Active({ connection, pushText }: { connection: Connection; pushText: string }) {
  const path = `/connections/${connection.service}`
  const [leaving, setLeaving] = useState(false)
  const sync = useAction({ run: () => api('POST', `${path}/sync`), done: 'Checking now' })
  const push = useAction({ run: (on: boolean) => api('PATCH', path, { push: on }) })
  const remove = useAction({ run: () => api('DELETE', path), done: 'Disconnected' })
  const facts = [
    connection.last_sync_at ? `checked ${ago(connection.last_sync_at)}` : 'the first check takes a minute',
    connection.received ? counted(connection.received, 'received') : '',
    connection.sent ? counted(connection.sent, 'sent') : '',
  ].filter(Boolean)
  return (
    <>
      <p role="status">
        Connected{connection.account && <> as <strong>{connection.account}</strong></>}<span className="muted">{connection.busy ? ', checking now…' : `, ${facts.join(', ')}.`}</span>
      </p>
      {connection.last_error && <p className="problem">{connection.last_error}</p>}
      <label className="check">
        <input type="checkbox" checked={connection.push} disabled={push.isPending} onChange={(e) => push.mutate(e.target.checked)} />
        <span>{pushText}</span>
      </label>
      <div className="row">
        <button type="button" className="button" disabled={connection.busy || sync.isPending} onClick={() => sync.mutate()}>
          <RefreshCw aria-hidden /> Check now
        </button>
        {leaving ? (
          <>
            <button type="button" className="button button-danger" onClick={() => remove.mutate()}>
              Disconnect, keep my library
            </button>
            <button type="button" className="button" onClick={() => setLeaving(false)}>
              Stay connected
            </button>
          </>
        ) : (
          <button type="button" className="button" onClick={() => setLeaving(true)}>
            Disconnect
          </button>
        )}
      </div>
    </>
  )
}

const listNames: Record<Handoff['list'], [string, string]> = { films: ['film', 'films'], watchlist: ['planned film', 'planned films'], books: ['book', 'books'] }

/** What waits for a site that only takes files, which the browser extension brings there. */
function Waiting({ service, name }: { service: string; name: string }) {
  const handoffs = useQuery({ queryKey: ['connections', 'handoffs'], queryFn: () => api<Handoff[]>('GET', '/handoffs') })
  const again = useAction({ run: (list: string) => api('DELETE', `/handoffs/${service}/${list}`) })
  if (handoffs.isError) return <p className="problem">{messageOf(handoffs.error)}</p>
  const lists = (handoffs.data ?? []).filter((h) => h.service === service)
  const count = (n: number, list: Handoff['list']) => `${n} ${listNames[list][n === 1 ? 0 : 1]}`
  const waiting = lists.filter((h) => h.titles > 0)
  return (
    <>
      <p>
        {waiting.length > 0 ? (
          <>
            <strong>{waiting.map((h) => count(h.titles, h.list)).join(' and ')}</strong> can go to {name}. Click the KeepTrack button in your browser’s toolbar and choose “Send”. It opens {name} with everything filled in, and you confirm it there.
          </>
        ) : (
          lists.length > 0 && `${name} has everything from here.`
        )}
      </p>
      {lists.map(
        (h) =>
          h.last_at && (
            <p className="muted" key={h.list}>
              {count(h.last_sent, h.list)} filled in {ago(h.last_at)}. Not confirmed there?{' '}
              <button type="button" className="link" disabled={again.isPending} onClick={() => again.mutate(h.list)}>
                Offer again
              </button>
            </p>
          ),
      )}
    </>
  )
}

function ProfileSection({ service, connection }: { service: (typeof profiles)[number]; connection: Connection | undefined }) {
  const [profile, setProfile] = useState('')
  const follow = useAction({ run: () => api('POST', `/connections/${service.id}`, { profile, push: true }), quiet: true })
  return (
    <section aria-label={service.name}>
      <Head {...service} />
      {connection ? (
        <>
          <Active connection={connection} pushText={`Offer my changes for ${service.name} in the browser extension`} />
          {connection.push && <Waiting service={service.id} name={service.name} />}
        </>
      ) : (
        <>
          <p className="muted">
            {service.gets}Your profile has to be public. For your full list, <Link to="/import">import its export file</Link> once.
          </p>
          <form
            className="joined"
            onSubmit={(e) => {
              e.preventDefault()
              follow.mutate()
            }}
          >
            <input aria-label={service.field} placeholder={service.placeholder} required value={profile} onChange={(e) => setProfile(e.target.value)} />
            <button type="submit" className="button" disabled={follow.isPending}>
              Follow
            </button>
          </form>
          <Outcome action={follow} />
        </>
      )}
      <p>
        Without the extension, or for your whole list: download{' '}
        {service.id === 'letterboxd' ? (
          <>
            <a href="/api/v1/export/letterboxd" download>
              your seen films
            </a>{' '}
            or{' '}
            <a href="/api/v1/export/letterboxd?list=planned" download>
              your planned films
            </a>{' '}
            and import the file on{' '}
            <a href="https://letterboxd.com/import/" target="_blank" rel="noreferrer">
              letterboxd.com/import
            </a>
          </>
        ) : (
          <>
            <a href="/api/v1/export/goodreads" download>
              your books
            </a>{' '}
            and import the file on{' '}
            <a href="https://www.goodreads.com/review/import" target="_blank" rel="noreferrer">
              goodreads.com/review/import
            </a>
          </>
        )}
        . Your notes are left out, because they would become public reviews there.
      </p>
    </section>
  )
}

/** The page to which MyAnimeList sends the person back. */
export function ConnectReturnPage() {
  useTitle('Connecting')
  const navigate = useNavigate()
  const finish = useAction({
    run: (answer: string) => api('POST', '/connections/myanimelist/finish', { answer }),
    done: 'MyAnimeList is connected',
    quiet: true,
    onDone: () => void navigate('/connections', { replace: true }),
  })
  const sent = useRef(false)
  const { mutate } = finish
  useEffect(() => {
    if (!sent.current) {
      sent.current = true
      mutate(location.href)
    }
  }, [mutate])
  return (
    <section className="narrow">
      <h1>Connecting MyAnimeList</h1>
      {finish.isError ? (
        <p className="problem" role="alert">
          {messageOf(finish.error)} <Link to="/connections">Back to connected services</Link>
        </p>
      ) : (
        <p className="muted">One moment…</p>
      )}
    </section>
  )
}
