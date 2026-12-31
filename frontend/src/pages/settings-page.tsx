import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link2, Palette } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'
import { Link } from 'react-router'

import { api, messageOf } from '../api'
import { Outcome } from '../components/outcome'
import { PageSettings } from '../components/page-settings'
import { useToast } from '../components/toast'
import { Words } from '../components/words'
import { ago, onDate } from '../format'
import { useAction, useTitle } from '../hooks'
import { t } from '../language'
import type { ImportSummary, Person, ServerStatus, SiteRule, Token } from '../types'

export function SettingsPage({ status }: { status: ServerStatus }) {
  useTitle(t('Settings'))
  const client = useQueryClient()
  useEffect(() => {
    document.getElementById(location.hash.slice(1))?.scrollIntoView()
  }, [])
  const signOut = useAction({ run: () => api('POST', '/logout'), onDone: () => void client.resetQueries() })
  return (
    <div className="narrow">
      <h1>{t('Settings')}</h1>
      <section>
        <h2>{t('Look and layout')}</h2>
        <p>{t('Colors, fonts, cover size, list view and what the Watch page shows.')}</p>
        <Link className="button" to="/customize">
          <Palette aria-hidden /> {t('Customize')}
        </Link>
      </section>
      <PageSettings />
      <section>
        <h2>{t('Connected services')}</h2>
        <p>{t('Keep AniList, MyAnimeList, Trakt, Simkl, Letterboxd and Goodreads in step with KeepTrack.')}</p>
        <Link className="button" to="/connections">
          <Link2 aria-hidden /> {t('Connect services')}
        </Link>
      </section>
      <Extension />
      <SaveButton />
      <TaughtSites />
      <Backup />
      <Password />
      {status.owner && <People />}
      <section>
        <h2>{t('This device')}</h2>
        <p>
          <Words text="Signed in as <0>{name}</0>." tags={[<strong />]} values={{ name: status.username ?? '' }} />
        </p>
        <button type="button" className="button" onClick={() => signOut.mutate()}>
          {t('Sign out')}
        </button>
      </section>
      <p className="muted credits">
        <a href="https://www.themoviedb.org">
          <img src="/tmdb.svg" alt="TMDB" width="92" height="12" />
        </a>
        <Words
          text="Anime details come from <0>AniList</0>, TV details from <1>TVmaze</1> under CC BY-SA, films from Cinemeta or <2>TMDB</2>, books from <3>Open Library</3>."
          tags={[<a href="https://anilist.co" />, <a href="https://www.tvmaze.com" />, <a href="https://www.themoviedb.org" />, <a href="https://openlibrary.org" />]}
        />{' '}
        {t('This product uses the TMDB API but is not endorsed or certified by TMDB.')} {t('KeepTrack uses Trakt but is not endorsed or certified by Trakt.')}{' '}
        <Words text="It can also stay in step with <0>Simkl</0>." tags={[<a href="https://simkl.com" />]} />{' '}
        <Words
          text="KeepTrack is free software under the AGPL-3.0: <0>source code</0>, <1>licenses of the software it contains</1>."
          tags={[<a href="https://github.com/4nonX/keeptrack" />, <a href="/licenses.txt" />]}
        />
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
      toast(t('Copied'))
    } catch {
      toast(t('Copying is blocked on plain http addresses. Select the code and copy it by hand.'), 'error')
    }
  }
  const create = useAction({
    run: () => api<{ token: string }>('POST', '/tokens', { name }),
    onDone: ({ token }) => {
      setShown({ name: name.trim() || t('Browser'), code: codeOf(token) })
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
    done: t('Disconnected'),
  })
  return (
    <section id="extension">
      <h2>{t('Browser extension')}</h2>
      <p>{t('It saves open tabs and your place in the shows and films in your library, on every site you allow and whichever account you use there.')}</p>
      <h3>Vivaldi, Helium, Chrome, Edge, Brave</h3>
      <ol className="steps">
        <li>
          <Words
            text="<0>Download the .zip</0> and unpack it to a place that you keep, not among your downloads. The browser reads the extension from there at every start."
            tags={[<a href="/keeptrack-extension.zip" download />]}
          />
        </li>
        <li>
          <Words text="Open <0>chrome://extensions</0>, turn on Developer mode, choose “Load unpacked” and pick the folder with the version in its name." tags={[<code />]} />
        </li>
      </ol>
      <h3>Floorp</h3>
      <ol className="steps">
        <li>
          <Words text="<0>Download the .xpi</0>." tags={[<a href="/keeptrack-extension.xpi" download />]} />
        </li>
        <li>
          <Words text="In <0>about:addons</0>, open the gear menu, choose “Install Add-on From File” and pick the .xpi. It stays installed." tags={[<code />]} />
        </li>
      </ol>
      <p className="muted">
        <Words
          text="Other browsers based on Firefox may first need <0>xpinstall.signatures.required</0> set to false in <1>about:config</1>. The regular Firefox ignores that and only keeps signed extensions, so follow the steps for Firefox below."
          tags={[<code />, <code />]}
        />
      </p>
      <h3>Ladybird</h3>
      <p className="muted">{t('Needs version 2026.51 or later, which exists for macOS and Linux.')}</p>
      <ol className="steps">
        <li>
          <Words text="<0>Download the .xpi</0>." tags={[<a href="/keeptrack-extension.xpi" download />]} />
        </li>
        <li>
          <Words text="Open <0>about:settings#advanced</0> and turn on “Allow unsigned extensions”." tags={[<code />]} />
        </li>
        <li>
          <Words
            text="In <0>about:extensions</0>, choose “Install from file…”, pick the .xpi, tick “I trust this extension” and choose “Add”. If the file is not listed, rename it to end in <1>.zip</1>."
            tags={[<code />, <code />]}
          />
        </li>
      </ol>
      <h3>{t('Android phone: Titanium')}</h3>
      <p className="muted">
        {t('Titanium is an open-source browser built on Vanadium, the browser of GrapheneOS, that also runs extensions. Chrome and Vanadium itself don’t run them.')}
      </p>
      <ol className="steps">
        <li>
          <Words text="Install <0>Titanium</0> and open this page in it." tags={[<a href="https://github.com/jqssun/android-titanium-browser/releases/latest" />]} />
        </li>
        <li>
          <Words text="<0>Download the .zip</0>. It stays packed." tags={[<a href="/keeptrack-extension.zip" download />]} />
        </li>
        <li>
          <Words text="Open <0>chrome://extensions</0>, go to the options of the extension “Titanium”, and choose the .zip under “Install from file”. Then confirm." tags={[<code />]} />
        </li>
      </ol>
      <h3>{t('Firefox on Android, and the regular Firefox')}</h3>
      <p className="muted">
        <Words
          text="Firefox only keeps extensions that Mozilla has signed. That is free, and the extension stays private: it is not listed anywhere. On GrapheneOS, its makers <0>advise against Firefox</0> for security reasons."
          tags={[<a href="https://grapheneos.org/usage#web-browsing" />]}
        />
      </p>
      <ol className="steps">
        <li>
          <Words text="<0>Download the .xpi</0>." tags={[<a href="/keeptrack-extension.xpi" download />]} />
        </li>
        <li>
          <Words
            text="Sign in at <0>addons.mozilla.org/developers</0> with a Mozilla account, submit a new add-on, choose “On your own” and upload the .xpi. Tick Firefox and Firefox for Android. The code is not minified, so no source code is needed."
            tags={[<a href="https://addons.mozilla.org/developers/" />]}
          />
        </li>
        <li>{t('When Mozilla’s email arrives, open the add-on there under “My Add-ons” and download the signed file.')}</li>
        <li>
          <Words
            text="On Android (Firefox 142 or later): in Settings, open “About Firefox” and tap the logo five times. Settings then has “Install extension from file”. On a computer: open <0>about:addons</0>, then “Install Add-on From File” in the gear menu."
            tags={[<code />]}
          />
        </li>
        <li>{t('After an update of KeepTrack, upload the new .xpi there as a new version, and install the signed file over the old one.')}</li>
      </ol>
      <h3>{t('Update the extension')}</h3>
      <p>{t('Install the new version with the same steps as above. Vivaldi, Helium, Chrome, Edge and Brave load it from its own new folder, Floorp and Firefox install it over the old one. The browser stays connected. Don’t remove the old version first, because browsers then delete the connection and the extension’s settings with it.')}</p>
      <p className="muted">
        {t('One exception: in Vivaldi, Helium, Chrome, Edge, Brave and Titanium, versions before 2.0 show up next to the new one. Connect the new version, choose that browser from the list, allow your sites there again, and then remove the old one.')}
      </p>
      <p className="muted">
        <Words
          text="If KeepTrack is gone or asks for a code again whenever the browser starts, remove every KeepTrack on <0>chrome://extensions</0>, unpack the download to a new place, load that folder and connect once more. Don’t unpack a new version over an older folder."
          tags={[<code />]}
        />
      </p>
      <h3>{t('Connect it')}</h3>
      <p>{t('Choose “Connect” on the page that opens when the extension is installed, or in its window in the toolbar or menu. This KeepTrack then opens, and you choose “Allow”. A browser that lost its connection gets it back the same way: choose it from the list there.')}</p>
      <h3>{t('Connection code')}</h3>
      <p>{t('The way by hand, for example if a browser reaches KeepTrack under another address than the one you downloaded the extension from. Create a code and paste it into the extension’s options.')}</p>
      <form
        className="joined"
        onSubmit={(e) => {
          e.preventDefault()
          create.mutate()
        }}
      >
        <input aria-label={t('Name for this browser')} placeholder={t('Name, such as Laptop')} value={name} onChange={(e) => setName(e.target.value)} />
        <button type="submit" className="button button-main" disabled={create.isPending}>
          {t('Create code')}
        </button>
      </form>
      {shown && (
        <div className="notice">
          <p>
            <Words
              text="This is the code of <0>{name}</0>. Open KeepTrack from this browser’s toolbar or menu and choose “Connect”, or paste the code into the extension of another browser. It gives access to your library, so keep it private."
              tags={[<strong />]}
              values={{ name: shown.name }}
            />
          </p>
          <div className="joined">
            <input readOnly data-keeptrack-code aria-label={t('Connection code')} value={shown.code} onFocus={(e) => e.target.select()} />
            <button type="button" className="button" onClick={() => void copy(shown.code)}>
              {t('Copy')}
            </button>
          </div>
        </div>
      )}
      {tokens.isError && <p className="problem">{messageOf(tokens.error)}</p>}
      <ul className="links browsers">
        {(tokens.data ?? []).map((token) => (
          <li key={token.id}>
            <strong>{token.name}</strong>
            <span className="muted">{token.last_used_at ? t('last used {when}', { when: ago(token.last_used_at) }) : t('created {date}, not used yet', { date: onDate(token.created_at) })}</span>
            <div className="row">
              <button type="button" className="button" aria-label={t('Copy code of {name}', { name: token.name })} disabled={grab.isPending} onClick={() => grab.mutate(token)}>
                {t('Copy code')}
              </button>
              <button type="button" className="button" aria-label={t('Disconnect {name}', { name: token.name })} onClick={() => remove.mutate(token.id)}>
                {t('Disconnect')}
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
  const add = useAction({ run: (input: { username: string; password: string }) => api('POST', '/people', input), onDone: reload, done: t('Added') })
  const remove = useAction({
    run: (id: string) => api('DELETE', `/people/${id}`),
    onDone: () => {
      setLeaving('')
      reload()
    },
    done: t('Removed'),
  })
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const form = event.currentTarget
    const data = new FormData(form)
    add.mutate({ username: String(data.get('username')), password: String(data.get('password')) }, { onSuccess: () => form.reset() })
  }
  return (
    <section aria-label={t('People')}>
      <h2>{t('People')}</h2>
      <p>{t('Everyone signs in with a name of their own and has their own library, connected services, browsers and look. Nobody sees another person’s library here.')}</p>
      {people.isError && <p className="problem">{messageOf(people.error)}</p>}
      <ul className="links">
        {(people.data ?? []).map((p) => (
          <li key={p.id}>
            <strong>{p.username}</strong>
            <span className="muted">{p.owner ? t('you, the owner of this server') : t('added {date}', { date: onDate(p.created_at) })}</span>
            {!p.owner && leaving !== p.id && (
              <button type="button" className="button" aria-label={t('Remove {name}', { name: p.username })} onClick={() => setLeaving(p.id)}>
                {t('Remove')}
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
              <Words
                text="This deletes the library and the login of <0>{name}</0> for good. If they want to keep it, they can download a backup in their settings first."
                tags={[<strong />]}
                values={{ name: p.username }}
              />
            </p>
            <div className="row">
              <button type="button" className="button button-danger" disabled={remove.isPending} onClick={() => remove.mutate(p.id)}>
                {t('Delete {name} and their library', { name: p.username })}
              </button>
              <button type="button" className="button" onClick={() => setLeaving('')}>
                {t('Keep')}
              </button>
            </div>
          </div>
        ))}
      <form className="fields" onSubmit={submit}>
        <label>
          {t('Name of the new person')}
          <input name="username" autoComplete="off" maxLength={100} required />
        </label>
        <label>
          {t('Their first password')}
          <input name="password" type="password" autoComplete="new-password" minLength={8} required />
        </label>
        <button type="submit" className="button" disabled={add.isPending}>
          {t('Add person')}
        </button>
      </form>
      <p className="muted">{t('Tell them the password. They can change it in their own settings.')}</p>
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
      <h2>{t('Any other browser')}</h2>
      <p>
        {t('Drag this button to your bookmarks bar. On any page, click it to save that page here, with its episode and, where it can see the player, the time. It needs no extension, but it can’t follow a video while you watch. After a “Resume” link, click it once to jump to the saved time.')}
      </p>
      <a ref={attach} className="button" onClick={(event) => event.preventDefault()}>
        {t('Save to KeepTrack')}
      </a>
      <p className="muted">{t('If dragging doesn’t work, make a new bookmark and paste this as its address:')}</p>
      <input readOnly aria-label={t('Bookmark address')} value={code} onFocus={(event) => event.target.select()} />
    </section>
  )
}

function TaughtSites() {
  const client = useQueryClient()
  const rules = useQuery({ queryKey: ['site-rules'], queryFn: () => api<SiteRule[]>('GET', '/site-rules') })
  const forget = useAction({
    run: (site: string) => api('DELETE', `/site-rules/${encodeURIComponent(site)}`),
    onDone: () => void client.invalidateQueries({ queryKey: ['site-rules'] }),
    done: t('Forgotten'),
  })
  if (!rules.data?.length) return null
  return (
    <section>
      <h2>{t('Sites you taught')}</h2>
      <p className="muted">{t('On these sites you pointed out where the title or episode is shown.')}</p>
      <ul className="links">
        {rules.data.map((r) => (
          <li key={r.site}>
            <strong>{r.site}</strong>
            <span />
            <button type="button" className="button" onClick={() => forget.mutate(r.site)}>
              {t('Forget')}
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
}

function Backup() {
  const restore = useAction({ run: async (file: File) => api<ImportSummary>('POST', '/restore', file), done: t('Backup restored'), quiet: true })
  return (
    <section>
      <h2>{t('Backup')}</h2>
      <p className="muted">{t('The file holds your whole library, but not the logins of connected services. Restoring adds what is missing and leaves existing items alone.')}</p>
      <div className="row">
        <a className="button" href="/api/v1/export" download>
          {t('Download backup')}
        </a>
        <label className="button file-button">
          {restore.isPending ? t('Restoring…') : t('Restore a backup')}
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
      <Outcome action={restore} busy={t('Restoring your backup. A large one can take a few minutes.')}>
        {(summary) => t('{n} items restored, {skipped} already here.', { n: summary.added, skipped: summary.skipped })}
      </Outcome>
    </section>
  )
}

function Password() {
  const client = useQueryClient()
  const change = useAction({
    run: (input: { current: string; new: string }) => api('POST', '/password', input),
    onDone: () => void client.invalidateQueries({ queryKey: ['tokens'] }),
    done: t('Password changed. Other devices are signed out and extensions are disconnected.'),
  })
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const form = event.currentTarget
    const data = new FormData(form)
    change.mutate({ current: String(data.get('current')), new: String(data.get('new')) }, { onSuccess: () => form.reset() })
  }
  return (
    <section>
      <h2>{t('Password')}</h2>
      <p>{t('A new password signs out your other devices and disconnects the extension in every browser. Connect it again afterwards.')}</p>
      <form className="fields" onSubmit={submit}>
        <label>
          {t('Current password')}
          <input name="current" type="password" autoComplete="current-password" required />
        </label>
        <label>
          {t('New password')}
          <input name="new" type="password" autoComplete="new-password" minLength={8} required />
        </label>
        <button type="submit" className="button" disabled={change.isPending}>
          {t('Change password')}
        </button>
      </form>
    </section>
  )
}
