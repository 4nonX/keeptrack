import { api, connection, ext, followed, refreshRules, ruleFor, ServerError, siteKey, sitePatterns } from './shared.js'

const scriptId = 'keeptrack-watch'

/** Runs the watcher wherever the person allowed it. */
async function register() {
  const { origins = [] } = await ext.permissions.getAll()
  const { sites = {} } = await ext.storage.local.get('sites')
  const existing = await ext.scripting.getRegisteredContentScripts({ ids: [scriptId] })
  if (existing.length > 0) await ext.scripting.unregisterContentScripts({ ids: [scriptId] })
  if (Object.keys(sites).length === 0 || origins.length === 0) return
  await ext.scripting.registerContentScripts([
    { id: scriptId, matches: origins, js: ['page.js', 'content.js'], allFrames: true, runAt: 'document_idle', persistAcrossSessions: true },
  ])
}

/** Finishes "Follow this site" once the browser has granted access. */
async function finishFollowing() {
  const { pending } = await ext.storage.local.get('pending')
  if (pending && (await ext.permissions.contains({ origins: sitePatterns(pending.url) }))) {
    const { sites = {} } = await ext.storage.local.get('sites')
    const site = siteKey(pending.url)
    sites[site] ??= { add: pending.add }
    await ext.storage.local.set({ sites })
    await ext.storage.local.remove('pending')
    await register()
    // The open page starts now, without a reload.
    await ext.scripting.executeScript({ target: { tabId: pending.tabId, allFrames: true }, files: ['page.js', 'content.js'] }).catch(() => undefined)
    return
  }
  await register()
}

async function unfollow(site) {
  const { sites = {} } = await ext.storage.local.get('sites')
  delete sites[site]
  await ext.storage.local.set({ sites })
  await register()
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

async function send(report) {
  try {
    return await api('POST', '/capture', report)
  } catch (error) {
    if (!isOffline(error)) throw error
    // The latest position per page is all that matters.
    await withQueue((queue) => [...queue.filter((r) => r.page.url !== report.page.url), report].slice(-200))
    throw error
  }
}

async function flush() {
  if (!(await connection())) return
  await withQueue(async (queue) => {
    const left = [...queue]
    while (left.length > 0) {
      try {
        await api('POST', '/capture', left[0])
      } catch (error) {
        if (isOffline(error)) break
        console.warn('KeepTrack: a saved report was refused', left[0].page.url, error)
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

async function onPlaying({ position, duration }, sender) {
  const tab = sender.tab
  const site = tab?.url ? await followed(tab.url) : null
  if (!site) return
  const read = await ext.tabs.sendMessage(tab.id, { type: 'read-page', rule: await ruleFor(tab.url) }, { frameId: 0 })
  if (!read) return
  // The player may sit in a frame that the page reader can't look into.
  read.page.has_video ||= duration >= 1200
  try {
    const { item } = await send({ page: read.page, mode: 'auto', create: site.add, position, duration })
    if (item) await badge(tab.id, '✓', '#0c5f63', `KeepTrack: saved “${item.title}”`)
  } catch (error) {
    await badge(tab.id, '!', '#a92c22', `KeepTrack: ${error.message}`)
  }
}

async function onPicked({ field, selector }, sender) {
  const rule = (await ruleFor(sender.tab.url)) ?? { title_selector: '', season_selector: '', episode_selector: '' }
  await api('PUT', '/site-rules', { ...rule, site: `${sender.tab.url}`, [`${field}_selector`]: selector })
  await refreshRules()
}

const handlers = { playing: onPlaying, picked: onPicked, 'finish-following': finishFollowing, unfollow: ({ site }) => unfollow(site) }

ext.runtime.onMessage.addListener((message, sender, reply) => {
  const handler = handlers[message.type]
  if (!handler) return false
  handler(message, sender).then(
    () => reply({ ok: true }),
    (error) => reply({ ok: false, error: error.message }),
  )
  return true
})

ext.permissions.onAdded.addListener(() => void finishFollowing())
ext.permissions.onRemoved.addListener(() => void register())
ext.alarms.onAlarm.addListener(() => {
  void flush()
  refreshRules().catch(() => undefined) // tried again at the next alarm
})
ext.runtime.onInstalled.addListener(async ({ reason }) => {
  await ext.alarms.create('sync', { periodInMinutes: 1 })
  await register()
  if (reason === 'install') await ext.runtime.openOptionsPage()
})
ext.runtime.onStartup.addListener(async () => {
  await ext.alarms.create('sync', { periodInMinutes: 1 })
  await register()
})
