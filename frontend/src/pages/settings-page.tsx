import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link2, Palette } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'
import { Link } from 'react-router'

import { api, messageOf } from '../api'
import { Outcome } from '../components/outcome'
import { PageSettings } from '../components/page-settings'
import { useToast } from '../components/toast'
import { ago, onDate } from '../format'
import { useAction, useTitle } from '../hooks'
import type { ImportSummary, Person, ServerStatus, SiteRule, Token } from '../types'

export function SettingsPage({ status }: { status: ServerStatus }) {
  useTitle('Settings')
  const client = useQueryClient()
  useEffect(() => {
    document.getElementById(location.hash.slice(1))?.scrollIntoView()
  }, [])
  const signOut = useAction({ run: () => api('POST', '/logout'), onDone: () => void client.resetQueries() })
  return (
    <div className="narrow">
      <h1>Settings</h1>
      <section>
        <h2>Look and layout</h2>
        <p>Colors, fonts, cover size, list view and what the Watch page shows.</p>
        <Link className="button" to="/customize">
          <Palette aria-hidden /> Customize
        </Link>
      </section>
      <PageSettings />
      <section>
        <h2>Connected services</h2>
        <p>Keep AniList, MyAnimeList, Trakt, Simkl, Letterboxd and Goodreads in step with KeepTrack.</p>
        <Link className="button" to="/connections">
          <Link2 aria-hidden /> Connect services
        </Link>
      </section>
      <Extension />
      <SaveButton />
      <TaughtSites />
      <Backup />
      <Password />
      {status.owner && <People />}
      <section>
        <h2>This device</h2>
        <p>
          Signed in as <strong>{status.username}</strong>.
        </p>
        <button type="button" className="button" onClick={() => signOut.mutate()}>
          Sign out
        </button>
      </section>
      <p className="muted credits">
        <a href="https://www.themoviedb.org">
          <img src="/tmdb.svg" alt="TMDB" width="92" height="12" />
        </a>
        KeepTrack {status.version}. Anime details come from <a href="https://anilist.co">AniList</a>, TV details from <a href="https://www.tvmaze.com">TVmaze</a> under CC BY-SA, films from
        Cinemeta or <a href="https://www.themoviedb.org">TMDB</a>, books from <a href="https://openlibrary.org">Open Library</a>. This product uses the TMDB API but is not endorsed or certified by TMDB.
        KeepTrack uses Trakt but is not endorsed or certified by Trakt. It can also stay in step with <a href="https://simkl.com">Simkl</a>.
        KeepTrack is free software under the AGPL-3.0: <a href="https://github.com/4nonX/keeptrack">source code</a>, <a href="/licenses.txt">licenses of the software it contains</a>.
      </p>
    </div>
  )
}

function Extension() {
  const client = useQueryClient()
  const toast = useToast()
  const tokens = useQuery({ queryKey: ['tokens'], queryFn: () => api<Token[]>('GET', '/tokens') })
  const [shown, setShown] = useState<{ name: string; code: string } | null>(null)
  const [name, setName] = useState('')
  const reload = () => void client.invalidateQueries({ queryKey: ['tokens'] })
  const codeOf = (token: string) => `${location.origin}/#keeptrack=${token}`
  const copy = async (code: string) => {
    try {
      await navigator.clipboard.writeText(code)
      toast('Copied')
    } catch {
      toast('Copying is blocked on plain http addresses. Select the code and copy it by hand.', 'error')
    }
  }
  const create = useAction({
    run: () => api<{ token: string }>('POST', '/tokens', { name }),
    onDone: ({ token }) => {
      setShown({ name: name.trim() || 'Browser', code: codeOf(token) })
      setName('')
      reload()
    },
  })
  const grab = useAction({
    run: ({ id }: Token) => api<{ token: string }>('GET', `/tokens/${id}`),
    onDone: ({ token }, { name: browser }) => {
      const code = codeOf(token)
      setShown({ name: browser, code })
      void copy(code)
    },
  })
  const remove = useAction({
    run: (id: string) => api('DELETE', `/tokens/${id}`),
    onDone: () => {
      setShown(null) // it may be the code that just stopped working
      reload()
    },
    done: 'Disconnected',
  })
  return (
    <section id="extension">
      <h2>Browser extension</h2>
      <p>It saves open tabs and your place in the shows and films in your library, on every site you allow and whichever account you use there.</p>
      <h3>Vivaldi, Helium, Chrome, Edge, Brave</h3>
      <ol className="steps">
        <li>
          <a href="/keeptrack-extension.zip" download>
            Download the .zip
          </a>{' '}
          and unpack it to a place that you keep, not among your downloads. The browser reads the extension from there at every start.
        </li>
        <li>
          Open <code>chrome://extensions</code>, turn on Developer mode, choose “Load unpacked” and pick the folder with the version in its name.
        </li>
      </ol>
      <h3>Floorp</h3>
      <ol className="steps">
        <li>
          <a href="/keeptrack-extension.xpi" download>
            Download the .xpi
          </a>
          .
        </li>
        <li>
          In <code>about:addons</code>, open the gear menu, choose “Install Add-on From File” and pick the .xpi. It stays installed.
        </li>
      </ol>
      <p className="muted">
        Other browsers based on Firefox may first need <code>xpinstall.signatures.required</code> set to false in <code>about:config</code>. The regular Firefox ignores that and only keeps signed extensions, so follow the steps for Firefox below.
      </p>
      <h3>Ladybird</h3>
      <p className="muted">Needs version 2026.51 or later, which exists for macOS and Linux.</p>
      <ol className="steps">
        <li>
          <a href="/keeptrack-extension.xpi" download>
            Download the .xpi
          </a>
          .
        </li>
        <li>
          Open <code>about:settings#advanced</code> and turn on “Allow unsigned extensions”.
        </li>
        <li>
          In <code>about:extensions</code>, choose “Install from file…”, pick the .xpi, tick “I trust this extension” and choose “Add”. If the file is not listed, rename it to end in <code>.zip</code>.
        </li>
      </ol>
      <h3>Android phone: Titanium</h3>
      <p className="muted">
        Titanium is an open-source browser built on Vanadium, the browser of GrapheneOS, that also runs extensions. Chrome and Vanadium itself don’t run them.
      </p>
      <ol className="steps">
        <li>
          Install <a href="https://github.com/jqssun/android-titanium-browser/releases/latest">Titanium</a> and open this page in it.
        </li>
        <li>
          <a href="/keeptrack-extension.zip" download>
            Download the .zip
          </a>
          . It stays packed.
        </li>
        <li>
          Open <code>chrome://extensions</code>, go to the options of the extension “Titanium”, and choose the .zip under “Install from file”. Then confirm.
        </li>
        <li>Create a connection code below. Leave this page open, open KeepTrack from the browser’s extensions menu and choose “Connect”.</li>
      </ol>
      <h3>Firefox on Android, and the regular Firefox</h3>
      <p className="muted">
        Firefox only keeps extensions that Mozilla has signed. That is free, and the extension stays private: it is not listed anywhere. On GrapheneOS, its makers <a href="https://grapheneos.org/usage#web-browsing">advise against Firefox</a> for security reasons.
      </p>
      <ol className="steps">
        <li>
          <a href="/keeptrack-extension.xpi" download>
            Download the .xpi
          </a>
          .
        </li>
        <li>
          Sign in at <a href="https://addons.mozilla.org/developers/">addons.mozilla.org/developers</a> with a Mozilla account, submit a new add-on, choose “On your own” and upload the .xpi. Tick Firefox and Firefox for Android. The code is not minified, so no source code is needed.
        </li>
        <li>When Mozilla’s email arrives, open the add-on there under “My Add-ons” and download the signed file.</li>
        <li>
          On Android (Firefox 142 or later): in Settings, open “About Firefox” and tap the logo five times. Settings then has “Install extension from file”. On a computer: open <code>about:addons</code>, then “Install Add-on From File” in the gear menu.
        </li>
        <li>After an update of KeepTrack, upload the new .xpi there as a new version, and install the signed file over the old one.</li>
      </ol>
      <h3>Update the extension</h3>
      <p>Install the new version with the same steps as above. Vivaldi, Helium, Chrome, Edge and Brave load it from its own new folder, Floorp and Firefox install it over the old one. The browser stays connected. Don’t remove the old version first, because browsers then delete the connection and the extension’s settings with it.</p>
      <p className="muted">
        One exception: in Vivaldi, Helium, Chrome, Edge, Brave and Titanium, versions before 2.0 show up next to the new one. Copy the code of that browser below, paste it into the new version, allow your sites there again, and then remove the old one.
      </p>
      <p className="muted">
        If KeepTrack is gone or asks for a code again whenever the browser starts, remove every KeepTrack on <code>chrome://extensions</code>, unpack the download to a new place, load that folder and connect once more. Don’t unpack a new version over an older folder.
      </p>
      <h3>Connection code</h3>
      <p>Each browser gets its own code. In the browser that you want to connect, create the code, leave this page open, open KeepTrack from the toolbar or menu and choose “Connect”. Or paste the code into the page that opens when the extension is installed. If a browser lost its connection, copy its code from the list and paste it there again.</p>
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
      {shown && (
        <div className="notice">
          <p>
            This is the code of <strong>{shown.name}</strong>. Open KeepTrack from this browser’s toolbar or menu and choose “Connect”, or paste the code into the extension of another browser. It gives access to your library, so keep it private.
          </p>
          <div className="joined">
            <input readOnly data-keeptrack-code aria-label="Connection code" value={shown.code} onFocus={(e) => e.target.select()} />
            <button type="button" className="button" onClick={() => void copy(shown.code)}>
              Copy
            </button>
          </div>
        </div>
      )}
      {tokens.isError && <p className="problem">{messageOf(tokens.error)}</p>}
      <ul className="links browsers">
        {(tokens.data ?? []).map((t) => (
          <li key={t.id}>
            <strong>{t.name}</strong>
            <span className="muted">{t.last_used_at ? `last used ${ago(t.last_used_at)}` : `created ${onDate(t.created_at)}, not used yet`}</span>
            <div className="row">
              <button type="button" className="button" aria-label={`Copy code of ${t.name}`} disabled={grab.isPending} onClick={() => grab.mutate(t)}>
                Copy code
              </button>
              <button type="button" className="button" aria-label={`Disconnect ${t.name}`} onClick={() => remove.mutate(t.id)}>
                Disconnect
              </button>
            </div>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** Who can use this server. Only its owner sees this. */
function People() {
  const client = useQueryClient()
  const people = useQuery({ queryKey: ['people'], queryFn: () => api<Person[]>('GET', '/people') })
  const [leaving, setLeaving] = useState('')
  const reload = () => void client.invalidateQueries({ queryKey: ['people'] })
  const add = useAction({ run: (input: { username: string; password: string }) => api('POST', '/people', input), onDone: reload, done: 'Added' })
  const remove = useAction({
    run: (id: string) => api('DELETE', `/people/${id}`),
    onDone: () => {
      setLeaving('')
      reload()
    },
    done: 'Removed',
  })
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const form = event.currentTarget
    const data = new FormData(form)
    add.mutate({ username: String(data.get('username')), password: String(data.get('password')) }, { onSuccess: () => form.reset() })
  }
  return (
    <section aria-label="People">
      <h2>People</h2>
      <p>Everyone signs in with a name of their own and has their own library, connected services, browsers and look. Nobody sees another person’s library here.</p>
      {people.isError && <p className="problem">{messageOf(people.error)}</p>}
      <ul className="links">
        {(people.data ?? []).map((p) => (
          <li key={p.id}>
            <strong>{p.username}</strong>
            <span className="muted">{p.owner ? 'you, the owner of this server' : `added ${onDate(p.created_at)}`}</span>
            {!p.owner && leaving !== p.id && (
              <button type="button" className="button" aria-label={`Remove ${p.username}`} onClick={() => setLeaving(p.id)}>
                Remove
              </button>
            )}
          </li>
        ))}
      </ul>
      {people.data
        ?.filter((p) => p.id === leaving)
        .map((p) => (
          <div className="notice" key={p.id} role="alert">
            <p>
              This deletes the library and the login of <strong>{p.username}</strong> for good. If they want to keep it, they can download a backup in their settings first.
            </p>
            <div className="row">
              <button type="button" className="button button-danger" disabled={remove.isPending} onClick={() => remove.mutate(p.id)}>
                Delete {p.username} and their library
              </button>
              <button type="button" className="button" onClick={() => setLeaving('')}>
                Keep
              </button>
            </div>
          </div>
        ))}
      <form className="fields" onSubmit={submit}>
        <label>
          Name of the new person
          <input name="username" autoComplete="off" maxLength={100} required />
        </label>
        <label>
          Their first password
          <input name="password" type="password" autoComplete="new-password" minLength={8} required />
        </label>
        <button type="submit" className="button" disabled={add.isPending}>
          Add person
        </button>
      </form>
      <p className="muted">Tell them the password. They can change it in their own settings.</p>
    </section>
  )
}

/** A bookmark that works where extensions don't. */
function SaveButton() {
  // On a page that was opened to resume a video, it moves the player there. Everywhere else it saves the page.
  const script = `(()=>{
    const v=[...document.querySelectorAll('video')].filter(v=>v.duration>=120&&v.duration<1/0).sort((a,b)=>b.duration-a.duration)[0];
    const m=/[#?&]keeptrack-t=(\\d+)$/.exec(location.href);
    if(v&&m){v.currentTime=m[1];history.replaceState(history.state,'',location.href.slice(0,m.index));return}
    const p=new URLSearchParams({url:location.href,title:document.title});
    if(v&&v.currentTime>=30){p.set('position',Math.floor(v.currentTime));p.set('duration',Math.floor(v.duration))}
    open('${location.origin}/add?'+p)
  })()`
  const code = `javascript:${encodeURIComponent(`void ${script.replace(/\n\s*/g, '')}`)}`
  // React refuses to write script addresses, and this one is meant to be kept as a bookmark.
  const attach = (link: HTMLAnchorElement | null) => link?.setAttribute('href', code)
  return (
    <section id="save-button">
      <h2>Any other browser</h2>
      <p>
        Drag this button to your bookmarks bar. On any page, click it to save that page here, with its episode and, where it can see the player, the time. It needs no extension, but it can’t follow a video while you watch. After a “Resume” link, click it once to jump to the saved time.
      </p>
      <a ref={attach} className="button" onClick={(event) => event.preventDefault()}>
        Save to KeepTrack
      </a>
      <p className="muted">If dragging doesn’t work, make a new bookmark and paste this as its address:</p>
      <input readOnly aria-label="Bookmark address" value={code} onFocus={(event) => event.target.select()} />
    </section>
  )
}

function TaughtSites() {
  const client = useQueryClient()
  const rules = useQuery({ queryKey: ['site-rules'], queryFn: () => api<SiteRule[]>('GET', '/site-rules') })
  const forget = useAction({
    run: (site: string) => api('DELETE', `/site-rules/${encodeURIComponent(site)}`),
    onDone: () => void client.invalidateQueries({ queryKey: ['site-rules'] }),
    done: 'Forgotten',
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
  const restore = useAction({ run: async (file: File) => api<ImportSummary>('POST', '/restore', file), done: 'Backup restored', quiet: true })
  return (
    <section>
      <h2>Backup</h2>
      <p className="muted">The file holds your whole library, but not the logins of connected services. Restoring adds what is missing and leaves existing items alone.</p>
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
      <Outcome action={restore} busy="Restoring your backup. A large one can take a few minutes.">
        {(summary) => `${summary.added} ${summary.added === 1 ? 'item' : 'items'} restored, ${summary.skipped} already here.`}
      </Outcome>
    </section>
  )
}

function Password() {
  const client = useQueryClient()
  const change = useAction({
    run: (input: { current: string; new: string }) => api('POST', '/password', input),
    onDone: () => void client.invalidateQueries({ queryKey: ['tokens'] }),
    done: 'Password changed. Other devices are signed out and extensions are disconnected.',
  })
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const form = event.currentTarget
    const data = new FormData(form)
    change.mutate({ current: String(data.get('current')), new: String(data.get('new')) }, { onSuccess: () => form.reset() })
  }
  return (
    <section>
      <h2>Password</h2>
      <p>A new password signs out your other devices and disconnects the extension in every browser. Connect it again afterwards.</p>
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
