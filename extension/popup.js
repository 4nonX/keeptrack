import { api, connection, ext, followed, kindOptions, originPattern, readPage, readPosition, refreshRules, siteKey, sitePatterns } from './shared.js'

const $ = (id) => document.getElementById(id)
const say = (text, problem = false) => {
  $('message').hidden = !text
  $('message').textContent = text
  $('message').className = problem ? 'problem' : 'good'
}

let tab
let read
let detected

const openPage = async (url) => {
  await ext.tabs.create({ url })
  window.close()
}

const showNumbers = () => {
  const episodic = $('kind').value === 'anime' || $('kind').value === 'tv'
  $('season-field').hidden = !episodic
  $('episode-field').hidden = !episodic
}

function showKnown(item) {
  $('known').hidden = !item
  if (!item) return
  const seen = item.watched_count > 0 ? `, ${item.watched_count}${item.total_episodes ? ` of ${item.total_episodes}` : ''} watched` : ''
  $('known').textContent = `In your library: ${item.title}${seen}`
}

async function showSite() {
  const site = await followed(tab.url)
  $('site').hidden = false
  $('follow').checked = site !== null
  $('follow-text').textContent = `Follow my progress on ${site?.site ?? siteKey(tab.url)}`
  $('add-field').hidden = site === null
  $('add').checked = site?.add ?? false
  const missing = []
  if (site) {
    for (const origin of read.players) {
      if (!(await ext.permissions.contains({ origins: [originPattern(origin)] }))) missing.push(origin)
    }
  }
  $('player').hidden = missing.length === 0
  $('player-name').textContent = missing.map((origin) => new URL(origin).hostname).join(', ')
  $('allow-player').onclick = async () => {
    void ext.storage.local.set({ pending: { url: tab.url, tabId: tab.id, add: site?.add ?? true } })
    if (await ext.permissions.request({ origins: missing.map(originPattern) })) {
      await ext.runtime.sendMessage({ type: 'finish-following' })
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
  const granted = await ext.permissions.request({ origins: [...sitePatterns(tab.url), ...read.players.map(originPattern)] })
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

for (const button of document.querySelectorAll('[data-pick]')) {
  button.addEventListener('click', async () => {
    await ext.scripting.executeScript({ target: { tabId: tab.id }, files: ['picker.js'] })
    await ext.scripting.executeScript({ target: { tabId: tab.id }, func: (field) => globalThis.keeptrackPick(field), args: [button.dataset.pick] })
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
    })
    say(created ? `Added “${item.title}”.` : `Updated “${item.title}”.`)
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

$('connect').addEventListener('click', () => {
  void ext.runtime.openOptionsPage()
  window.close()
})
$('all-tabs').addEventListener('click', () => void openPage(ext.runtime.getURL('tabs.html')))
$('open').addEventListener('click', async () => void openPage((await connection()).server))

const siteNames = { letterboxd: 'Letterboxd', goodreads: 'Goodreads' }
const listNames = { films: ['film', 'films'], watchlist: ['planned film', 'planned films'], books: ['book', 'books'] }

/** Offers what Letterboxd and Goodreads don't know yet. They take it only as a file on their own pages. */
async function showWaiting() {
  const waiting = (await api('GET', '/handoffs')).filter((h) => h.titles > 0)
  $('send').hidden = waiting.length === 0
  $('send').replaceChildren(
    ...waiting.map(({ service, list, url, titles }) => {
      const button = document.createElement('button')
      button.type = 'button'
      button.textContent = `Send ${titles} ${listNames[list][titles === 1 ? 0 : 1]} to ${siteNames[service]}`
      button.addEventListener('click', async () => {
        // The browser may close this window while it asks, so the background script finishes the job.
        void ext.storage.session.set({ wantSend: { service, list, url } })
        if (!(await ext.permissions.request({ origins: sitePatterns(url) }))) {
          await ext.storage.session.remove('wantSend')
          return
        }
        const answer = await ext.runtime.sendMessage({ type: 'hand-over' })
        if (answer?.ok) window.close()
        else say(answer?.error ?? 'That did not work. Try again.', true)
      })
      return button
    }),
  )
}

async function start() {
  kindOptions($('kind'), 'link')
  if (!(await connection())) {
    say('Follow what you watch on any site, in one library on your own server.')
    $('connect').hidden = false
    return
  }
  $('more').hidden = false
  showWaiting().catch(() => undefined) // the rest of this window says what is wrong
  // The tests open this page in a tab and name the page to look at.
  const wanted = Number(new URLSearchParams(location.search).get('tab'))
  tab = wanted ? await ext.tabs.get(wanted) : (await ext.tabs.query({ active: true, currentWindow: true }))[0]
  if (!tab?.url || !siteKey(tab.url)) {
    say('This page can’t be saved. Open a web page first.')
    return
  }
  try {
    await refreshRules()
    read = await readPage(tab)
  } catch (error) {
    say(error.status === undefined ? `The browser does not let extensions read this page. (${error.message})` : error.message, true)
    $('connect').hidden = error.status !== 401
    return
  }
  try {
    const preview = await api('POST', '/preview', read.page)
    detected = preview.detection
    $('title').value = detected.title
    kindOptions($('kind'), detected.kind)
    $('season').value = detected.season || ''
    $('episode').value = detected.episode || ''
    showNumbers()
    showKnown(preview.item)
    $('save').hidden = false
    await showSite()
  } catch (error) {
    say(error.message, true)
  }
}

void start()
