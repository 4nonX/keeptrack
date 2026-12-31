import { t, translatePage } from './language.js'
import { api, connectAt, connection, ext, followed, homeServer, kindOptions, missingPlayers, nameOf, originPattern, parseCode, readPage, readPosition, refreshRules, siteKey, sitePatterns } from './shared.js'

await translatePage()

const $ = (id) => document.getElementById(id)
const say = (text, problem = false) => {
  $('message').hidden = !text
  $('message').textContent = text
  $('message').className = problem ? 'problem' : 'good'
}

let tab
let read
let players = [] // addresses of players that KeepTrack may not read yet
let detected
let version = '' // the cut of a film that the page or the library names

const openPage = async (url) => {
  await ext.tabs.create({ url })
  window.close()
}

/** Season 0 holds the specials. An empty field means that the page does not say. */
const shownSeason = () => String(detected.special ? 0 : detected.season || '')
const shownEpisode = () => String(detected.episode || '')
const corrected = () => $('season').value !== shownSeason() || $('episode').value !== shownEpisode()

/** Says that a changed number is remembered. Only regular episodes that the page numbers itself can be. */
function showLearning() {
  const whole = (value) => value !== '' && Number.isInteger(Number(value))
  $('learn').hidden =
    $('episode-field').hidden || !corrected() || detected.special || $('season').value === '0' || !detected.episode || !whole(shownEpisode()) || !whole($('episode').value) || Number($('episode').value) === 0
}
$('season').addEventListener('input', showLearning)
$('episode').addEventListener('input', showLearning)

const showNumbers = () => {
  const episodic = $('kind').value === 'anime' || $('kind').value === 'tv'
  $('season-field').hidden = !episodic
  $('episode-field').hidden = !episodic
  $('version-field').hidden = $('kind').value !== 'movie'
  showLearning()
  $('done').textContent = $('kind').value === 'book' ? t('Read') : t('Watched')
}

function showKnown(item) {
  $('known').hidden = !item
  if (!item) return
  const { watched_count: n, total_episodes: total } = item
  let seen = ''
  if (item.kind === 'book') {
    if (item.status === 'completed') seen = t('read')
    else if (n > 0) seen = total ? t('page {page} of {total}', { page: n, total }) : t('page {page}', { page: n })
  } else if (n > 0) seen = total ? t('{n} of {total} watched', { n, total }) : t('{n} watched', { n })
  $('known').textContent = [t('In your library: {name}', { name: nameOf(item) }), seen].filter(Boolean).join(', ')
}

async function showSite() {
  const site = await followed(tab.url)
  $('site').hidden = false
  $('follow').checked = site !== null
  $('follow-text').textContent = t('Follow my progress on {site}', { site: site?.site ?? siteKey(tab.url) })
  $('add-field').hidden = site === null
  $('add').checked = site?.add ?? false
  players = await missingPlayers(tab)
  $('player').hidden = players.length === 0
  $('player-name').textContent = players.map((origin) => new URL(origin).hostname).join(', ')
  $('allow-player').onclick = async () => {
    if (site) void ext.storage.local.set({ pending: { url: tab.url, tabId: tab.id, add: site.add } })
    if (await ext.permissions.request({ origins: players.map(originPattern) })) {
      if (site) await ext.runtime.sendMessage({ type: 'finish-following' })
      await showSite()
    }
  }
}

$('follow').addEventListener('change', async () => {
  if (!$('follow').checked) {
    const site = await followed(tab.url)
    if (site) await ext.runtime.sendMessage({ type: 'unfollow', site: site.site })
    await showSite()
    return
  }
  // Videos from YouTube and the like are often watched once, so only saved ones are followed there.
  const add = detected?.kind !== 'video'
  // The browser may close this window while it asks, so the background script finishes the job.
  void ext.storage.local.set({ pending: { url: tab.url, tabId: tab.id, add } })
  const granted = await ext.permissions.request({ origins: [...sitePatterns(tab.url), ...players.map(originPattern)] })
  if (granted) await ext.runtime.sendMessage({ type: 'finish-following' })
  else await ext.storage.local.remove('pending')
  await showSite()
})

$('add').addEventListener('change', async () => {
  const site = await followed(tab.url)
  const { sites = {} } = await ext.storage.local.get('sites')
  if (site) sites[site.site] = { ...sites[site.site], add: $('add').checked }
  await ext.storage.local.set({ sites })
})

/** What the picker says on the page, which can't load the words itself. Phones have no pointer to click with. */
function pickerWords(field) {
  const touch = matchMedia('(pointer: coarse)').matches
  const texts = {
    title: {
      ask: touch ? t('Tap the name of the show on this page.') : t('Click the name of the show on this page.'),
      nothing: touch ? t('There is no text there. Tap the name itself.') : t('There is no text there. Click the name itself.'),
    },
    season: {
      ask: touch ? t('Tap the season on this page.') : t('Click the season on this page.'),
      nothing: touch ? t('There is no number there. Tap the season number itself.') : t('There is no number there. Click the season number itself.'),
    },
    episode: {
      ask: touch ? t('Tap the episode on this page.') : t('Click the episode on this page.'),
      nothing: touch ? t('There is no number there. Tap the episode number itself.') : t('There is no number there. Click the episode number itself.'),
    },
  }
  return { ...texts[field], stop: t('Stop'), done: t('Got it: “{found}”. KeepTrack will look there on this site from now on.'), failed: t('That could not be saved.') }
}

for (const button of document.querySelectorAll('[data-pick]')) {
  button.addEventListener('click', async () => {
    await ext.scripting.executeScript({ target: { tabId: tab.id }, files: ['picker.js'] })
    await ext.scripting.executeScript({ target: { tabId: tab.id }, func: (field, words) => globalThis.keeptrackPick(field, words), args: [button.dataset.pick, pickerWords(button.dataset.pick)] })
    window.close()
  })
}

$('kind').addEventListener('change', showNumbers)
$('save').addEventListener('submit', async (event) => {
  event.preventDefault()
  const choice = event.submitter?.value ?? 'save'
  const episodic = !$('episode-field').hidden
  const buttons = [...$('save').querySelectorAll('button')]
  buttons.forEach((b) => (b.disabled = true))
  try {
    const { item, created } = await api('POST', '/capture', {
      page: read.page,
      ...(choice === 'watched' ? {} : await readPosition(tab)),
      mode: choice === 'watched' ? 'watched' : 'save',
      title: $('title').value.trim() === detected.title ? '' : $('title').value.trim(),
      kind: $('kind').value === detected.kind ? '' : $('kind').value,
      season: episodic ? Number($('season').value) : 0,
      episode: episodic ? Number($('episode').value) : 0,
      special: episodic && $('season').value === '0',
      corrected: episodic && corrected(),
      // "Theatrical" is the server's word for the usual version.
      version: $('version-field').hidden || $('version').value.trim() === version ? '' : $('version').value.trim() || 'Theatrical',
    })
    say(created ? t('Added “{name}”.', { name: nameOf(item) }) : t('Updated “{name}”.', { name: nameOf(item) }))
    showKnown(item)
    if (choice === 'close') {
      await ext.tabs.remove(tab.id)
      window.close()
    }
  } catch (error) {
    say(error.message, true)
  } finally {
    buttons.forEach((b) => (b.disabled = false))
  }
})

/** The connection code that KeepTrack's settings show in this tab. A page can only offer its own server. */
async function codeOnPage() {
  const answers = await ext.scripting
    .executeScript({ target: { tabId: tab.id }, func: () => document.querySelector('input[data-keeptrack-code]')?.value ?? '' })
    .catch(() => []) // not a page that extensions may read
  const to = parseCode(answers[0]?.result ?? '')
  return to?.server === new URL(tab.url).origin ? to : null
}

/** Shows the button that connects this browser, with the code from the open page if there is one. */
async function offerConnection() {
  const to = tab?.url && siteKey(tab.url) ? await codeOnPage() : null
  const server = to?.server ?? (await homeServer())
  $('connect').hidden = false
  $('connect').textContent = server ? t('Connect to {name}', { name: new URL(server).host }) : t('Connect to KeepTrack')
  $('connect').onclick = async () => {
    if (!server) {
      void ext.runtime.openOptionsPage()
      window.close()
      return
    }
    if (!to) {
      try {
        await connectAt(server)
        window.close()
      } catch (error) {
        say(error.message, true)
      }
      return
    }
    // The browser may close this window while it asks, so the background script finishes the job.
    void ext.storage.session.set({ wantConnect: to })
    if (!(await ext.permissions.request({ origins: [originPattern(to.server)] }))) {
      await ext.storage.session.remove('wantConnect')
      say(t('The extension needs permission to talk to your server.'), true)
      return
    }
    const answer = await ext.runtime.sendMessage({ type: 'finish-connecting' })
    if (!answer?.ok) {
      say(answer?.error ?? t('That did not work. Try again.'), true)
      return
    }
    $('connect').hidden = true
    say(t('This browser is connected. To save your place in videos by itself, KeepTrack needs access to the sites you watch on: choose “Allow all sites” in the extension’s options, or open a video and turn on “Follow my progress” here.'))
  }
}

$('all-tabs').addEventListener('click', () => void openPage(ext.runtime.getURL('tabs.html')))
$('open').addEventListener('click', async () => void openPage((await connection()).server))

const siteNames = { letterboxd: 'Letterboxd', goodreads: 'Goodreads' }
const sending = {
  films: (values) => t('Send {n} films to {name}', values),
  watchlist: (values) => t('Send {n} planned films to {name}', values),
  books: (values) => t('Send {n} books to {name}', values),
}

/** Offers what Letterboxd and Goodreads don't know yet. They take it only as a file on their own pages. */
async function showWaiting() {
  const waiting = (await api('GET', '/handoffs')).filter((h) => h.titles > 0)
  $('send').hidden = waiting.length === 0
  $('send').replaceChildren(
    ...waiting.map(({ service, list, url, titles }) => {
      const button = document.createElement('button')
      button.type = 'button'
      button.textContent = sending[list]({ n: titles, name: siteNames[service] })
      button.addEventListener('click', async () => {
        // The browser may close this window while it asks, so the background script finishes the job.
        void ext.storage.session.set({ wantSend: { service, list, url } })
        if (!(await ext.permissions.request({ origins: sitePatterns(url) }))) {
          await ext.storage.session.remove('wantSend')
          return
        }
        const answer = await ext.runtime.sendMessage({ type: 'hand-over' })
        if (answer?.ok) window.close()
        else say(answer?.error ?? t('That did not work. Try again.'), true)
      })
      return button
    }),
  )
}

async function start() {
  kindOptions($('kind'), 'link')
  // The tests open this page in a tab and name the page to look at.
  const wanted = Number(new URLSearchParams(location.search).get('tab'))
  tab = wanted ? await ext.tabs.get(wanted) : (await ext.tabs.query({ active: true, currentWindow: true }))[0]
  if (!(await connection())) {
    say(t('Follow what you watch on any site, in one library on your own server.'))
    await offerConnection()
    return
  }
  $('more').hidden = false
  showWaiting().catch(() => undefined) // the rest of this window says what is wrong
  if (!tab?.url || !siteKey(tab.url)) {
    say(t('This page can’t be saved. Open a web page first.'))
    return
  }
  try {
    await refreshRules()
    read = await readPage(tab)
  } catch (error) {
    say(error.status === undefined ? `${t('The browser does not let extensions read this page.')} (${error.message})` : error.message, true)
    if (error.status === 401) await offerConnection()
    return
  }
  try {
    const preview = await api('POST', '/preview', read.page)
    detected = preview.detection
    $('title').value = detected.title
    kindOptions($('kind'), detected.kind)
    $('season').value = shownSeason()
    $('episode').value = shownEpisode()
    version = preview.item?.kind === 'movie' ? preview.item.version : detected.version
    $('version').value = version
    showNumbers()
    showKnown(preview.item)
    $('save').hidden = false
    await showSite()
  } catch (error) {
    say(error.message, true)
  }
}

void start()
