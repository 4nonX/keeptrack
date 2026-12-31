import { languageReady, t } from './language.js'
import { api, belongsTo, connection, connectTo, everywhere, ext, hostPattern, originPattern, parseCode, followed, missingPlayers, notAllowed, refreshRules, request, ruleFor, ServerError, siteKey, sitePatterns } from './shared.js'

const scriptId = 'keeptrack-watch'

const linksId = 'keeptrack-links'
const hookId = 'keeptrack-hook'
const markId = 'keeptrack-mark'

let lastRegister = Promise.resolve()
/** Runs the scripts where they are needed, one change at a time. */
function register() {
  lastRegister = lastRegister.then(registerNow, registerNow)
  return lastRegister
}

/** The watcher runs wherever the person allowed it: links from KeepTrack continue on sites that aren't followed, too. */
async function registerNow() {
  const { origins = [] } = await ext.permissions.getAll()
  const to = await connection()
  const existing = await ext.scripting.getRegisteredContentScripts({ ids: [scriptId, linksId, hookId, markId] })
  if (existing.length > 0) await ext.scripting.unregisterContentScripts({ ids: existing.map((script) => script.id) })
  if (origins.length === 0) return
  const home = to && originPattern(to.server)
  const links = home && (await ext.permissions.contains({ origins: [home] })) ? [{ id: linksId, matches: [home], js: ['links.js'], runAt: 'document_start', persistAcrossSessions: true }] : []
  // Players also sit in frames that a page fills itself. Those have no address of their own and count as part of that page.
  const everyFrame = { matches: origins, allFrames: true, matchOriginAsFallback: true, persistAcrossSessions: true }
  await ext.scripting.registerContentScripts([
    ...links,
    { id: markId, matches: origins, js: ['mark.js'], runAt: 'document_start', persistAcrossSessions: true },
    { ...everyFrame, id: hookId, js: ['hook.js'], runAt: 'document_start', world: 'MAIN' },
    { ...everyFrame, id: scriptId, js: ['page.js', 'content.js'], runAt: 'document_idle' },
  ])
}

/** Finishes "Follow this site" once the browser has granted access. */
async function finishFollowing() {
  const { pending } = await ext.storage.local.get('pending')
  if (pending && (await ext.permissions.contains({ origins: sitePatterns(pending.url) }))) {
    const { sites = {} } = await ext.storage.local.get('sites')
    const site = siteKey(pending.url)
    if (!sites[site] || sites[site].off) sites[site] = { add: pending.add }
    await ext.storage.local.set({ sites })
    await ext.storage.local.remove('pending')
  }
  await register()
  await watchOpenTabs()
}

/** Open pages of followed sites, and players that may be read since now, start without a reload. */
async function watchOpenTabs() {
  await Promise.all(
    (await ext.tabs.query({})).map(async (tab) => {
      if (tab.discarded || !tab.url || !(await followed(tab.url))) return
      await badge(tab.id, '', '#0c5f63', 'KeepTrack')
      await ext.scripting.executeScript({ target: { tabId: tab.id, allFrames: true }, files: ['hook.js'], world: 'MAIN' }).catch(() => undefined)
      await ext.scripting.executeScript({ target: { tabId: tab.id, allFrames: true }, files: ['page.js', 'content.js'] }).catch(() => undefined)
      // The page may have named its players before the site was followed.
      await onPlayers({ players: await missingPlayers(tab) }, { tab })
    }),
  )
}

/** Finishes "Connect" from the popup once the browser has granted access to the server. */
async function finishConnecting() {
  const { wantConnect } = await ext.storage.session.get('wantConnect')
  if (!wantConnect || !(await ext.permissions.contains({ origins: [originPattern(wantConnect.server)] }))) return
  await ext.storage.session.remove('wantConnect')
  await connectTo(wantConnect)
}

/** How long a page may take to be allowed, with signing in on the way. */
const connectFor = 15 * 60_000

let lastConnect = Promise.resolve()
/** Opens the server's page where the person allows this browser, once the browser has granted access to the server. */
function connectAtHome() {
  const run = async () => {
    const { wantHome } = await ext.storage.session.get('wantHome')
    if (!wantHome || !(await ext.permissions.contains({ origins: [hostPattern(wantHome)] }))) return
    // The browser may report the permission a second time, but the page opens once.
    await ext.storage.session.remove('wantHome')
    const tab = await ext.tabs.create({ url: `${wantHome}/connect/browser` })
    await ext.storage.session.set({ connecting: { tabId: tab.id, host: new URL(wantHome).host, until: Date.now() + connectFor } })
    // The page may have loaded before this was stored.
    if ((await ext.tabs.get(tab.id)).status === 'complete') await greet(tab.id)
  }
  const work = lastConnect.then(run)
  lastConnect = work.catch(() => undefined)
  return work
}

/** The connection that waits in this tab, as long as it shows the server it is for. */
async function connectingIn(tab) {
  const { connecting } = await ext.storage.session.get('connecting')
  if (!connecting || connecting.tabId !== tab?.id || Date.now() > connecting.until || !tab.url) return null
  return new URL(tab.url).host === connecting.host ? connecting : null
}

/** Tells the server's page that the extension is there. The way to it may lead over a sign-in page elsewhere, so every page in that tab is tried. */
async function greet(tabId) {
  if (await connectingIn(await ext.tabs.get(tabId))) await ext.scripting.executeScript({ target: { tabId }, files: ['connect.js'] })
}

/** The person allowed this browser. Only the page that "Connect" opened may say so, and only for its own server. */
async function onTakeCode({ code }, { tab, frameId }) {
  const to = parseCode(code)
  if (frameId !== 0 || !to || !(await connectingIn(tab)) || new URL(tab.url).origin !== to.server) throw new ServerError(0, t('This page can’t connect the extension any more. Choose “Connect” in it again.'))
  await connectTo(to)
  await ext.storage.session.remove('connecting')
}

async function unfollow(site) {
  const { sites = {} } = await ext.storage.local.get('sites')
  sites[site] = { off: true } // without this it would be followed again, like every other site
  await ext.storage.local.set({ sites })
  await register()
}

/** Follows a site again that was turned off: like every other site, or by itself if the others are off. */
async function followAgain(site) {
  const { sites = {}, followAll = true } = await ext.storage.local.get(['sites', 'followAll'])
  if (followAll) delete sites[site]
  else sites[site] = { add: false }
  await ext.storage.local.set({ sites })
  await watchOpenTabs()
}

let lastChange = Promise.resolve()
/** Changes the list of unsent reports, one change at a time. */
function withQueue(change) {
  const run = async () => {
    const { queue = [] } = await ext.storage.local.get('queue')
    await ext.storage.local.set({ queue: await change(queue) })
  }
  // A failed change must not stop the ones after it.
  lastChange = lastChange.then(run, run)
  return lastChange
}

const isOffline = (error) => error instanceof ServerError && (error.status === 0 || error.status === 401 || error.status >= 500)

/** Reports a position. `at` is when the video was there, which matters if the report has to wait. */
async function send(report, at) {
  const to = await connection()
  try {
    return await api('POST', '/capture', report)
  } catch (error) {
    if (!isOffline(error)) throw error
    // The latest position per page is all that matters.
    await withQueue((queue) => [...queue.filter((r) => r.page.url !== report.page.url), { ...report, at, person: to?.person }].slice(-200))
    throw error
  }
}

async function flush() {
  await withQueue(async (queue) => {
    const left = [...queue]
    while (left.length > 0) {
      const to = await connection()
      if (!to) break
      const { person, at, ...report } = left[0]
      if (person && to.person && person !== to.person) {
        // This browser was handed to somebody else, whose library is not the place for it.
        left.shift()
        continue
      }
      try {
        // The server must not take it for news. Clocks can differ, so it hears how long ago this was.
        await request(to, 'POST', '/capture', { ...report, age: at ? Math.max(1, Math.round((Date.now() - at) / 1000)) : 0 })
      } catch (error) {
        if (isOffline(error)) break
        console.warn('KeepTrack: a saved report was refused', report.page.url, error)
      }
      left.shift()
    }
    return left
  })
}

const badge = async (tabId, text, color, title) => {
  try {
    await ext.action.setBadgeBackgroundColor({ tabId, color })
    await ext.action.setBadgeText({ tabId, text })
    await ext.action.setTitle({ tabId, title })
  } catch {
    // The tab was closed.
  }
}

const videosKept = 20
let lastNote = Promise.resolve()
/** Remembers which page a video belongs to. When a tab closes, the page can't be asked any more. */
function note(id, page, site) {
  const run = async () => {
    const { seen = [] } = await ext.storage.session.get('seen')
    await ext.storage.session.set({ seen: [...seen.filter((s) => s.id !== id), { id, page, site }].slice(-videosKept) })
  }
  lastNote = lastNote.then(run, run)
  return lastNote
}

async function noted(id) {
  await lastNote.catch(() => undefined)
  const { seen = [] } = await ext.storage.session.get('seen')
  return seen.find((s) => s.id === id) ?? null
}

async function readNow(tab) {
  const site = tab?.url ? await followed(tab.url) : null
  if (!site) return null
  const read = await ext.tabs.sendMessage(tab.id, { type: 'read-page', rule: await ruleFor(tab.url) }, { frameId: 0 }).catch(() => null)
  return read && { page: read.page, site }
}

async function onStarted({ id }, sender) {
  const read = await readNow(sender.tab)
  if (read) await note(id, read.page, read.site)
}

const withoutMark = (address) => address.replace(/#.*$/, '')
const resumeKey = (tab) => `resume-${tab.id}`

const startOf = (address) => Number(/[#?&]keeptrack-t=(\d+)$/.exec(address)?.[1] ?? 0)
/** How long a page may take to settle on its address. Many sites rewrite it while they load. */
const settlesFor = 20_000

/** A link from KeepTrack was opened. The player that should jump may sit in another frame. */
async function onResumeAt({ at, url }, sender) {
  await ext.storage.session.set({ [resumeKey(sender.tab)]: { at, page: withoutMark(url), until: Date.now() + settlesFor } })
}

async function onResumePoint(_message, sender) {
  const tab = sender.tab
  if (!tab?.url) return null
  // A player can be ready before the page around it has handed over the start time.
  const inAddress = startOf(tab.url)
  if (inAddress) return { at: inAddress }
  const key = resumeKey(tab)
  const { [key]: wanted } = await ext.storage.session.get(key)
  const page = withoutMark(tab.url)
  if (!wanted || (wanted.page !== page && (Date.now() > wanted.until || siteKey(wanted.page) !== siteKey(page)))) return null
  if (wanted.page !== page) await ext.storage.session.set({ [key]: { ...wanted, page } })
  return { at: wanted.at }
}

async function onResumed(_message, { tab }) {
  await ext.storage.session.remove(resumeKey(tab))
  const site = tab.url ? await followed(tab.url) : null
  if (!site || site.jumps || site.byDefault) return
  const { sites = {} } = await ext.storage.local.get('sites')
  sites[site.site] = { ...sites[site.site], jumps: true }
  await ext.storage.local.set({ sites })
}

/** Per video: when its newest report was made, the one that waits, and the work in progress. */
const reports = new Map()

/** Saves one report per video at a time. The newest always wins, so a slow one can't move the position back. */
function onPlaying(report, sender) {
  const video = reports.get(report.id) ?? { newest: 0, next: null, work: null }
  if (report.at <= video.newest) return video.work ?? Promise.resolve()
  video.newest = report.at
  video.next = { report, sender }
  reports.set(report.id, video)
  video.work ??= (async () => {
    try {
      while (video.next) {
        const { report: now, sender: from } = video.next
        video.next = null
        await save(now, from)
      }
    } finally {
      video.work = null
    }
  })()
  return video.work
}

/** Names that the site gave the browser's media controls help where the page itself names no episode. */
const withNames = (page, names = []) => ({
  ...page,
  title: page.title || names[0] || '',
  episode_hints: [...page.episode_hints, ...names.filter((name) => !/^\d+$/.test(name))], // a bare number may be a title, such as “1917”
})

async function save({ id, at, leaving, position, duration, names }, sender) {
  const tab = sender.tab
  const read = (leaving && (await noted(id))) || (await readNow(tab)) || (await noted(id))
  if (!read) return
  const { site } = read
  if (!leaving) await note(id, read.page, site).catch(() => undefined)
  // The player may sit in a frame that the page reader can't look into.
  read.page.has_video ||= duration >= 1200
  try {
    const { item } = await send({ page: withNames(read.page, names), mode: 'auto', create: site.add, position, duration }, at)
    if (item) await badge(tab.id, '✓', '#0c5f63', `KeepTrack: ${t('saved “{name}”', { name: item.title })}`)
  } catch (error) {
    await badge(tab.id, '!', '#a92c22', `KeepTrack: ${error.message}`)
  }
}

/** Without access to the player, nothing is saved. The toolbar button says so, and its window has the button to allow it. */
async function onPlayers({ players }, { tab }) {
  // Only sites that the person chose are worth a warning. Any page may show a video from elsewhere.
  const site = tab?.url ? await followed(tab.url) : null
  if (!site || site.byDefault) return
  const missing = await notAllowed(players)
  if (missing.length === 0) return
  const names = missing.map((origin) => new URL(origin).hostname).join(', ')
  await badge(tab.id, '!', '#a92c22', t('KeepTrack can’t see the player from {names}, so your place is not saved. Open KeepTrack here and choose “Allow it”.', { names }))
}

/** Opens a link that continues a video. If this browser can't jump there yet, a page explains it and offers what is missing. */
async function onOpenLink({ url }, { tab }) {
  const site = await followed(url)
  // Which address the player comes from only shows once the page is open. A jump that worked before is proof enough.
  const ready = site && (await ext.permissions.contains({ origins: sitePatterns(url) })) && (site.jumps || (await ext.permissions.contains(everywhere)))
  const address = ready ? url : `${ext.runtime.getURL('resume.html')}#${encodeURIComponent(url)}`
  const opened = await ext.tabs.create({ url: address, index: tab.index + 1, openerTabId: tab.id })
  // The site may take the start time out of its address before anything can read it there.
  if (ready) await onResumeAt({ at: startOf(url), url }, { tab: opened })
}

async function onPicked({ field, selector }, sender) {
  const rule = (await ruleFor(sender.tab.url)) ?? { title_selector: '', season_selector: '', episode_selector: '' }
  await api('PUT', '/site-rules', { ...rule, site: `${sender.tab.url}`, [`${field}_selector`]: selector })
  await refreshRules()
}

/** How long a page may take to show its import form, with signing in on the way. */
const handOverFor = 15 * 60_000

/** Opens the import page of a site, for a file that the person asked to send in the popup. */
let lastHandOver = Promise.resolve()
function startHandOver() {
  const run = async () => {
    const { wantSend } = await ext.storage.session.get('wantSend')
    if (!wantSend || !(await ext.permissions.contains({ origins: sitePatterns(wantSend.url) }))) return
    // The browser may report the permission a second time, but the page opens once.
    await ext.storage.session.remove('wantSend')
    const file = await api('GET', `/handoffs/${wantSend.service}/${wantSend.list}`)
    // Opened with its address at once: a blank tab that is sent on right away sometimes never loads.
    const tab = await ext.tabs.create({ url: file.url })
    await ext.storage.session.set({ handOver: { tabId: tab.id, until: Date.now() + handOverFor, file } })
    // The page may have loaded before the file was stored.
    if ((await ext.tabs.get(tab.id)).status === 'complete') await continueHandOver(tab.id)
  }
  const work = lastHandOver.then(run)
  lastHandOver = work.catch(() => undefined)
  return work
}

/** What the page of the other site is told to show, because it can't load the words itself. */
const handOverWords = (n) => ({
  close: t('Close'),
  ready: t('KeepTrack has {n} titles ready. It adds the file as soon as this page shows its import form. Sign in or open “Import” here if you have to.', { n }),
  refused: t('This browser does not let KeepTrack fill in the form. Download the file from Connected services in KeepTrack instead.'),
  done: t('KeepTrack put {n} titles into this form. Check the list and confirm the import here.', { n }),
})

/** The page may send the person to sign in first, so every page in that tab is tried. */
async function continueHandOver(tabId) {
  const { handOver } = await ext.storage.session.get('handOver')
  if (handOver?.tabId !== tabId) return
  if (Date.now() > handOver.until) {
    await ext.storage.session.remove('handOver')
    return
  }
  const { url, titles, name, csv } = handOver.file
  const tab = await ext.tabs.get(tabId)
  if (!tab.url || !belongsTo(siteKey(tab.url), siteKey(url))) return
  await languageReady
  await ext.scripting.executeScript({ target: { tabId }, files: ['hand-over.js'] })
  await ext.scripting.executeScript({ target: { tabId }, func: (file, words) => globalThis.keeptrackHandOver(file, words), args: [{ url, name, csv }, handOverWords(titles)] })
}

async function onHandedOver(_message, sender) {
  const { handOver } = await ext.storage.session.get('handOver')
  if (!handOver || handOver.tabId !== sender.tab?.id) return
  await ext.storage.session.remove('handOver')
  const { service, list, entries } = handOver.file
  await api('POST', `/handoffs/${service}/${list}`, { entries })
  await showWaiting()
}

/** Shows on the toolbar button how many changes wait for Letterboxd and Goodreads. */
async function showWaiting() {
  const waiting = (await connection()) ? (await api('GET', '/handoffs')).reduce((sum, h) => sum + h.titles, 0) : 0
  await ext.action.setBadgeBackgroundColor({ color: '#0c5f63' })
  await ext.action.setBadgeText({ text: waiting > 0 ? String(Math.min(waiting, 999)) : '' })
}

ext.tabs.onUpdated.addListener((tabId, change) => {
  if (change.status !== 'complete') return
  continueHandOver(tabId).catch((error) => console.warn('KeepTrack: the file was not handed over', error))
  greet(tabId).catch((error) => console.warn('KeepTrack: could not connect', error))
})

const handlers = { started: onStarted, playing: onPlaying, players: onPlayers, 'open-link': onOpenLink, 'resume-at': onResumeAt, 'resume-point': onResumePoint, resumed: onResumed, picked: onPicked, 'hand-over': startHandOver, 'handed-over': onHandedOver, 'finish-connecting': finishConnecting, 'connect-at-home': connectAtHome, 'take-code': onTakeCode, 'open-options': async () => void (await ext.runtime.openOptionsPage()), 'finish-following': finishFollowing, unfollow: ({ site }) => unfollow(site), 'follow-again': ({ site }) => followAgain(site) }

ext.runtime.onMessage.addListener((message, sender, reply) => {
  const handler = handlers[message.type]
  if (!handler) return false
  languageReady.then(() => handler(message, sender)).then(
    (answer) => reply({ ok: true, ...answer }),
    (error) => reply({ ok: false, error: error.message }),
  )
  return true
})

ext.tabs.onRemoved.addListener((tabId) => void ext.storage.session.remove(resumeKey({ id: tabId })))
// Messages that a page sends while it closes can get lost, but the end of a connection is always noticed.
const freshFor = 5000
ext.runtime.onConnect.addListener((port) => {
  if (port.name !== 'position') return
  let last = null
  port.onMessage.addListener((message) => (last = message))
  port.onDisconnect.addListener(() => {
    // A playing video reports every second. An older position was saved when the video paused,
    // and sending it again could overwrite what was watched since.
    if (last && Date.now() - last.at < freshFor) {
      onPlaying({ ...last, leaving: true }, port.sender).catch((error) => console.warn('KeepTrack: the last position was not saved', error))
    }
  })
})

ext.permissions.onAdded.addListener(() => {
  void finishFollowing()
  finishConnecting().catch((error) => console.warn('KeepTrack: could not connect', error))
  connectAtHome().catch((error) => console.warn('KeepTrack: could not connect', error))
  startHandOver().catch((error) => console.warn('KeepTrack: the file was not handed over', error))
})
ext.storage.onChanged.addListener((changes, area) => {
  if (area === 'local' && changes.server) register().catch((error) => console.warn('KeepTrack: could not start', error))
})
ext.permissions.onRemoved.addListener(async () => {
  void register()
  // It may have been the player's address, so earlier jumps prove nothing any more.
  const { sites = {} } = await ext.storage.local.get('sites')
  for (const site of Object.values(sites)) delete site.jumps
  await ext.storage.local.set({ sites })
})
ext.alarms.onAlarm.addListener(() => {
  void flush()
  // Both are tried again at the next alarm.
  refreshRules().catch(() => undefined)
  showWaiting().catch(() => undefined)
})
ext.runtime.onInstalled.addListener(async ({ reason }) => {
  await ext.alarms.create('sync', { periodInMinutes: 1 })
  await register()
  // Pages that are open keep the old version, which can't report any more.
  await watchOpenTabs()
  // Some browsers call every start an installation. A browser that is connected has nothing to do on that page.
  if (reason === 'install' && !(await connection())) await ext.runtime.openOptionsPage()
})
ext.runtime.onStartup.addListener(async () => {
  await ext.alarms.create('sync', { periodInMinutes: 1 })
  await register()
})
