import { useQuery } from '@tanstack/react-query'
import { ExternalLink, RefreshCw } from 'lucide-react'
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Link, useNavigate } from 'react-router'

import { api, messageOf } from '../api'
import { Outcome } from '../components/outcome'
import { Words } from '../components/words'
import { ago } from '../format'
import { useAction, useTitle } from '../hooks'
import { listed, said, t } from '../language'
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
    covers: t('Anime'),
    appPage: 'https://anilist.co/settings/developer',
    steps: <Words text="Create a client with any name and this redirect address: <0>{address}</0>" tags={[<code />]} values={{ address: 'https://anilist.co/api/v2/oauth/pin' }} />,
    secret: 'none',
  },
  {
    id: 'myanimelist',
    name: 'MyAnimeList',
    covers: t('Anime'),
    appPage: 'https://myanimelist.net/apiconfig',
    steps: <Words text="Create an ID with the app type “web” and this redirect address: <0>{address}</0>" tags={[<code />]} values={{ address: redirect }} />,
    secret: 'optional',
  },
  {
    id: 'trakt',
    name: 'Trakt',
    covers: t('Films and TV'),
    appPage: 'https://trakt.tv/oauth/applications',
    steps: <Words text="Create an app with any name and this redirect address: <0>{address}</0>" tags={[<code />]} values={{ address: 'urn:ietf:wg:oauth:2.0:oob' }} />,
    secret: 'required',
    note: t('This is also the way to Moviebase, which other apps can’t connect to directly. Turn on Trakt in Moviebase’s settings too, and both stay in step through it.'),
  },
  {
    id: 'simkl',
    name: 'Simkl',
    covers: t('Films, TV and anime'),
    appPage: 'https://simkl.com/settings/developer/',
    steps: t('Create an app for AUTH V2 that signs in with a device code.'),
    secret: 'optional',
  },
]

const profiles = [
  { id: 'letterboxd', name: 'Letterboxd', covers: t('Films'), field: t('User name or profile address'), placeholder: 'https://letterboxd.com/you', gets: t('It brings in the films you log.') },
  { id: 'goodreads', name: 'Goodreads', covers: t('Books'), field: t('Address of your profile'), placeholder: 'https://www.goodreads.com/user/show/123-you', gets: t('It brings in title, author, cover and stars of the books you read, are reading and want to read, up to 100 each. Goodreads shows other apps no reading dates or reviews.') },
]

export function ConnectionsPage() {
  useTitle(t('Connected services'))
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
      <h1>{t('Connected services')}</h1>
      <section>
        <p>
          <Words
            text="KeepTrack checks these every half hour. If a title moved on in both places, the further progress wins. Nothing is ever deleted, neither here nor there. To bring in a whole list once, <0>import a file</0>."
            tags={[<Link to="/import" />]}
          />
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
        <Active connection={connection} pushText={t('Send my progress and ratings from here')} />
        {service.note && <p className="muted">{service.note}</p>}
      </section>
    )
  return (
    <section aria-label={service.name}>
      <Head {...service} />
      {connection?.last_error && <p className="problem">{said(connection.last_error)}</p>}
      {connection?.state === 'pending' ? (
        <Login service={service} connection={connection} />
      ) : open || connection ? (
        <Setup service={service} connection={connection} onCancel={() => setOpen(false)} />
      ) : (
        <>
          {service.note && <p className="muted">{service.note}</p>}
          <button type="button" className="button" onClick={() => setOpen(true)}>
            {t('Connect {name}', { name: service.name })}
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
      <p>{t('{name} only lets registered apps in, and your KeepTrack is an app of your own. Registering it is free and done once.', { name: service.name })}</p>
      <ol className="steps">
        <li>
          <Words text="Open <0>{address}</0>." tags={[<a href={service.appPage} target="_blank" rel="noreferrer" />]} values={{ address: service.appPage.replace(/^https:\/\/|\/$/g, '') }} />
        </li>
        <li>{service.steps}</li>
        <li>{t('Copy what it shows into these fields.')}</li>
      </ol>
      <form className="fields" onSubmit={submit}>
        <label>
          {t('Client ID')}
          <input name="id" required autoComplete="off" defaultValue={connection?.client_id ?? ''} />
        </label>
        {service.secret !== 'none' && (
          <label>
            {service.secret === 'required' ? t('Client secret') : t('Client secret, if it shows one')}
            <input
              name="secret"
              type="password"
              autoComplete="off"
              required={service.secret === 'required' && !connection}
              placeholder={connection?.client_id ? t('Saved. Leave empty to keep it.') : ''}
            />
          </label>
        )}
        <label className="check">
          <input name="push" type="checkbox" defaultChecked={connection?.push ?? true} />
          <span>{t('Also send my progress and ratings from here to {name}', { name: service.name })}</span>
        </label>
        <div className="row">
          <button type="submit" className="button button-main" disabled={start.isPending}>
            {t('Continue')}
          </button>
          <button type="button" className="button" onClick={() => (connection ? remove.mutate() : onCancel())}>
            {connection ? t('Remove') : t('Cancel')}
          </button>
        </div>
        <Outcome action={start} busy={t('Asking {name} whether it accepts your app.', { name: service.name })} />
      </form>
    </>
  )
}

/** Step two: approval on the service's own page. */
function Login({ service, connection }: { service: AccountService; connection: Connection }) {
  const [answer, setAnswer] = useState('')
  const finish = useAction({ run: () => api('POST', `/connections/${service.id}/finish`, { answer }), done: t('{name} is connected', { name: service.name }), quiet: true })
  const cancel = useAction({ run: () => api('DELETE', `/connections/${service.id}`) })
  const byCode = connection.user_code !== ''
  return (
    <>
      {byCode ? (
        <p>
          {t('Enter this code on {name}:', { name: service.name })} <strong className="user-code">{connection.user_code}</strong>
        </p>
      ) : (
        <p>{t('Approve KeepTrack on {name}.', { name: service.name })}</p>
      )}
      <div className="row">
        <a className="button button-main" href={connection.open_url} target="_blank" rel="noreferrer">
          <ExternalLink aria-hidden /> {t('Open {name}', { name: service.name })}
        </a>
        <button type="button" className="button" onClick={() => cancel.mutate()}>
          {t('Cancel')}
        </button>
      </div>
      {byCode ? (
        <p className="muted" role="status">
          {t('Waiting for your approval. This page notices it by itself.')}
        </p>
      ) : (
        <>
          <p className="muted">
            {service.id === 'anilist'
              ? t('AniList then shows a long token. Paste it here. If it shows an error after you signed in, the client ID or the redirect address of your client is wrong: choose Cancel and check both.')
              : t('You are then sent back to KeepTrack and it is done. If that page does not open, paste its address here.')}
          </p>
          <form
            className="joined"
            onSubmit={(e) => {
              e.preventDefault()
              finish.mutate()
            }}
          >
            <input aria-label={service.id === 'anilist' ? t('Token') : t('Address')} required autoComplete="off" value={answer} onChange={(e) => setAnswer(e.target.value)} />
            <button type="submit" className="button" disabled={finish.isPending}>
              {t('Finish')}
            </button>
          </form>
          <Outcome action={finish} />
        </>
      )}
    </>
  )
}

function Active({ connection, pushText }: { connection: Connection; pushText: string }) {
  const path = `/connections/${connection.service}`
  const [leaving, setLeaving] = useState(false)
  const sync = useAction({ run: () => api('POST', `${path}/sync`), done: t('Checking now') })
  const push = useAction({ run: (on: boolean) => api('PATCH', path, { push: on }) })
  const remove = useAction({ run: () => api('DELETE', path), done: t('Disconnected') })
  const facts = [
    connection.last_sync_at ? t('checked {when}', { when: ago(connection.last_sync_at) }) : t('the first check takes a minute'),
    connection.received ? t('{n} titles received', { n: connection.received }) : '',
    connection.sent ? t('{n} titles sent', { n: connection.sent }) : '',
  ].filter(Boolean)
  return (
    <>
      <p role="status">
        {connection.account ? <Words text="Connected as <0>{name}</0>" tags={[<strong />]} values={{ name: connection.account }} /> : t('Connected')}
        <span className="muted">, {connection.busy ? t('checking now…') : `${facts.join(', ')}.`}</span>
      </p>
      {connection.last_error && <p className="problem">{said(connection.last_error)}</p>}
      <label className="check">
        <input type="checkbox" checked={connection.push} disabled={push.isPending} onChange={(e) => push.mutate(e.target.checked)} />
        <span>{pushText}</span>
      </label>
      <div className="row">
        <button type="button" className="button" disabled={connection.busy || sync.isPending} onClick={() => sync.mutate()}>
          <RefreshCw aria-hidden /> {t('Check now')}
        </button>
        {leaving ? (
          <>
            <button type="button" className="button button-danger" onClick={() => remove.mutate()}>
              {t('Disconnect, keep my library')}
            </button>
            <button type="button" className="button" onClick={() => setLeaving(false)}>
              {t('Stay connected')}
            </button>
          </>
        ) : (
          <button type="button" className="button" onClick={() => setLeaving(true)}>
            {t('Disconnect')}
          </button>
        )}
      </div>
    </>
  )
}

const counted: Record<Handoff['list'], (n: number) => string> = {
  films: (n) => t('{n} films', { n }),
  watchlist: (n) => t('{n} planned films', { n }),
  books: (n) => t('{n} books', { n }),
}

/** What waits for a site that only takes files, which the browser extension brings there. */
function Waiting({ service, name }: { service: string; name: string }) {
  const handoffs = useQuery({ queryKey: ['connections', 'handoffs'], queryFn: () => api<Handoff[]>('GET', '/handoffs') })
  const again = useAction({ run: (list: string) => api('DELETE', `/handoffs/${service}/${list}`) })
  if (handoffs.isError) return <p className="problem">{messageOf(handoffs.error)}</p>
  const lists = (handoffs.data ?? []).filter((h) => h.service === service)
  const waiting = lists.filter((h) => h.titles > 0)
  return (
    <>
      <p>
        {waiting.length > 0 ? (
          <Words
            text="<0>{titles}</0> can go to {name}. Click the KeepTrack button in your browser’s toolbar and choose “Send”. It opens {name} with everything filled in, and you confirm it there."
            tags={[<strong />]}
            values={{ name, titles: listed(waiting.map((h) => counted[h.list](h.titles))) }}
          />
        ) : (
          lists.length > 0 && t('{name} has everything from here.', { name })
        )}
      </p>
      {lists.map(
        (h) =>
          h.last_at && (
            <p className="muted" key={h.list}>
              {t('{titles} filled in {when}. Not confirmed there?', { titles: counted[h.list](h.last_sent), when: ago(h.last_at) })}{' '}
              <button type="button" className="link" disabled={again.isPending} onClick={() => again.mutate(h.list)}>
                {t('Offer again')}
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
          <Active connection={connection} pushText={t('Offer my changes for {name} in the browser extension', { name: service.name })} />
          {connection.push && <Waiting service={service.id} name={service.name} />}
        </>
      ) : (
        <>
          <p className="muted">
            {service.gets} <Words text="Your profile has to be public. For your full list, <0>import its export file</0> once." tags={[<Link to="/import" />]} />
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
              {t('Follow')}
            </button>
          </form>
          <Outcome action={follow} />
        </>
      )}
      <p>
        {service.id === 'letterboxd' ? (
          <Words
            text="Without the extension, or for your whole list: download <0>your seen films</0> or <1>your planned films</1> and import the file on <2>{address}</2>."
            tags={[<a href="/api/v1/export/letterboxd" download />, <a href="/api/v1/export/letterboxd?list=planned" download />, <a href="https://letterboxd.com/import/" target="_blank" rel="noreferrer" />]}
            values={{ address: 'letterboxd.com/import' }}
          />
        ) : (
          <Words
            text="Without the extension, or for your whole list: download <0>your books</0> and import the file on <1>{address}</1>."
            tags={[<a href="/api/v1/export/goodreads" download />, <a href="https://www.goodreads.com/review/import" target="_blank" rel="noreferrer" />]}
            values={{ address: 'goodreads.com/review/import' }}
          />
        )}{' '}
        {t('Your notes are left out, because they would become public reviews there.')}
      </p>
    </section>
  )
}

/** The page to which MyAnimeList sends the person back. */
export function ConnectReturnPage() {
  useTitle(t('Connecting'))
  const navigate = useNavigate()
  const finish = useAction({
    run: (answer: string) => api('POST', '/connections/myanimelist/finish', { answer }),
    done: t('{name} is connected', { name: 'MyAnimeList' }),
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
      <h1>{t('Connecting {name}', { name: 'MyAnimeList' })}</h1>
      {finish.isError ? (
        <p className="problem" role="alert">
          {messageOf(finish.error)} <Link to="/connections">{t('Back to connected services')}</Link>
        </p>
      ) : (
        <p className="muted">{t('One moment…')}</p>
      )}
    </section>
  )
}
