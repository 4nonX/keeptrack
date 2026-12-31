// Shared by the background script and the extension's own pages.

import { said, t } from './language.js'

export const ext = globalThis.browser ?? globalThis.chrome

export class ServerError extends Error {
  constructor(status, message) {
    super(message)
    this.status = status
  }
}

export async function connection() {
  const { server, token, person } = await ext.storage.local.get(['server', 'token', 'person'])
  return server && token ? { server, token, person } : null
}

export async function request(to, method, path, body) {
  let response
  try {
    response = await fetch(`${to.server}/api/v1${path}`, {
      method,
      credentials: 'omit',
      headers: { Authorization: `Bearer ${to.token}`, ...(body === undefined ? {} : { 'Content-Type': 'application/json' }) },
      body: body === undefined ? undefined : JSON.stringify(body),
      // A report that hangs is kept and sent again later, so newer ones don't have to wait for it.
      signal: path === '/capture' ? AbortSignal.timeout(15_000) : undefined,
    })
  } catch {
    throw new ServerError(0, t('Can’t reach {server}. Check that the server is running and that this device can open it.', { server: to.server }))
  }
  const data = await response.json().catch(() => null)
  if (response.status === 401) throw new ServerError(401, t('KeepTrack no longer accepts this browser. Connect it again.'))
  if (!response.ok) throw new ServerError(response.status, data?.error ? said(data.error) : t('The server answered with an error ({status}).', { status: response.status }))
  return data
}

export async function api(method, path, body) {
  const to = await connection()
  if (!to) throw new ServerError(401, t('Connect this browser to KeepTrack first.'))
  return request(to, method, path, body)
}

/** Reads a code like "http://nas:8080/#keeptrack=TOKEN". */
export function parseCode(text) {
  let url
  try {
    url = new URL(text.trim())
  } catch {
    return null
  }
  const token = new URLSearchParams(url.hash.slice(1)).get('keeptrack')
  return token && /^https?:$/.test(url.protocol) ? { server: url.origin, token } : null
}

/** Keeps a connection code, once its server accepts it. */
export async function connectTo(to) {
  const status = await request(to, 'GET', '/status')
  if (!status.signed_in) throw new ServerError(401, t('KeepTrack does not know this code. Copy another one from its settings, or create a new one.'))
  await ext.storage.local.set({ ...to, person: status.person })
  await refreshRules()
}

/** The server that this browser belongs to: the one it was connected to, or else the one this extension was downloaded from. */
export async function homeServer() {
  const { server } = await ext.storage.local.get('server')
  if (server) return server
  try {
    const { server: from } = await (await fetch(ext.runtime.getURL('home.json'))).json()
    const url = new URL(from)
    return /^https?:$/.test(url.protocol) ? url.origin : ''
  } catch {
    return '' // packed without an address
  }
}

/** Access to a server, whether it answers with https or without. */
export const hostPattern = (server) => `*://${new URL(server).hostname}/*`

/** Has the person allow this browser on the server's own page. Needs a click, for the browser's question. */
export async function connectAt(server) {
  // The browser may close the popup while it asks, so the background script finishes the job.
  void ext.storage.session.set({ wantHome: server })
  if (!(await ext.permissions.request({ origins: [hostPattern(server)] }))) {
    await ext.storage.session.remove('wantHome')
    throw new ServerError(0, t('The extension needs permission to talk to your server.'))
  }
  const answer = await ext.runtime.sendMessage({ type: 'connect-at-home' })
  if (!answer?.ok) throw new ServerError(0, answer?.error ?? t('That did not work. Try again.'))
}

/** The permission pattern for an address. Patterns have no port. */
export function originPattern(address) {
  const url = new URL(address)
  return `${url.protocol}//${url.hostname}/*`
}

/** The name under which a site's settings are kept. */
export function siteKey(address) {
  try {
    const url = new URL(address)
    return /^https?:$/.test(url.protocol) ? url.hostname.replace(/^www\./, '') : ''
  } catch {
    return ''
  }
}

export const belongsTo = (host, site) => host === site || host.endsWith(`.${site}`)

/**
 * Settings of the followed site that an address is on: { site, add }, or null.
 * Every site that the browser lets KeepTrack see is followed, for titles that are in the library, unless the person turned that off.
 */
export async function followed(address) {
  const host = siteKey(address)
  if (!host) return null
  const { sites = {}, followAll = true, server } = await ext.storage.local.get(['sites', 'followAll', 'server'])
  const site = Object.keys(sites).find((s) => belongsTo(host, s))
  if (site) return sites[site].off ? null : { site, ...sites[site] }
  if (!followAll || !server || new URL(address).origin === new URL(server).origin) return null
  return (await ext.permissions.contains({ origins: [originPattern(address)] })) ? { site: host, add: false, byDefault: true } : null
}

export const sitePatterns = (address) => {
  const host = siteKey(address)
  // Numeric addresses and local names have no subdomains.
  const single = !host.includes('.') || host.startsWith('[') || /^[\d.]+$/.test(host)
  return single ? [`*://${host}/*`] : [`*://${host}/*`, `*://*.${host}/*`]
}

/** What the person taught about a site, kept locally so progress is read between refreshes. */
export async function ruleFor(address) {
  const host = siteKey(address)
  const { rules = [] } = await ext.storage.local.get('rules')
  return rules.find((r) => host && belongsTo(host, r.site)) ?? null
}

export async function refreshRules() {
  const to = await connection()
  if (to && !to.person) {
    // Connected before several people could share a server, so ask whose code this is.
    const { person } = await request(to, 'GET', '/status')
    if (person && (await connection())?.token === to.token) await ext.storage.local.set({ person })
  }
  await ext.storage.local.set({ rules: await api('GET', '/site-rules') })
}

/** Reads the page in a tab. Needs access to the tab. */
export async function readPage(tab) {
  await ext.scripting.executeScript({ target: { tabId: tab.id }, files: ['page.js'] })
  const [result] = await ext.scripting.executeScript({
    target: { tabId: tab.id },
    func: (rule) => globalThis.keeptrackReadPage(rule),
    args: [await ruleFor(tab.url)],
  })
  return result.result
}

/** Runs a function in every frame of a tab that KeepTrack may read, and returns the answers. None from a tab that is asleep, closed or stuck. */
async function inFrames(tab, func) {
  if (tab.discarded) return [] // asking would load the page again
  const target = { tabId: tab.id, allFrames: true }
  const look = ext.scripting
    .executeScript({ target, files: ['page.js'] })
    .then(() => ext.scripting.executeScript({ target, func }))
    .then((frames) => frames.flatMap((frame) => frame.result ?? []))
    .catch(() => [])
  // A tab that hangs must not hold up the others.
  return Promise.race([look, new Promise((resolve) => setTimeout(resolve, 3000, []))])
}

/** The addresses among these that KeepTrack may not read yet. */
export async function notAllowed(origins) {
  const unique = [...new Set(origins)]
  const allowed = await Promise.all(unique.map((origin) => ext.permissions.contains({ origins: [originPattern(origin)] })))
  return unique.filter((_, index) => !allowed[index])
}

/** Addresses of players in a tab that KeepTrack may not read yet. A player can sit in a frame within a frame. */
export const missingPlayers = async (tab) => notAllowed(await inFrames(tab, () => globalThis.keeptrackPlayers()))

/** Where the video in a tab is: { position, duration }. Zero when there is none, or when the browser gives no access. */
export async function readPosition(tab) {
  const found = await inFrames(tab, () =>
    globalThis
      .keeptrackFind('video')
      .filter((v) => Number.isFinite(v.duration) && v.duration >= 120 && v.currentTime >= 30)
      .map((v) => ({ position: Math.floor(v.currentTime), duration: Math.floor(v.duration) })),
  )
  return found.sort((a, b) => b.duration - a.duration)[0] ?? { position: 0, duration: 0 }
}

/** 284 becomes "4:44". */
export const clock = (seconds) => {
  const [hours, minutes, rest] = [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
  return [...(hours ? [hours, String(minutes).padStart(2, '0')] : [minutes]), String(rest).padStart(2, '0')].join(':')
}

/** Access to every site, which people may choose so that they aren't asked for each player. */
export const everywhere = { origins: ['*://*/*'] }

const kinds = () => ({ anime: t('Anime'), tv: t('TV show'), movie: t('Movie'), book: t('Book'), video: t('Video'), link: t('Bookmark') })

export function kindOptions(select, value) {
  select.replaceChildren(...Object.entries(kinds()).map(([key, name]) => new Option(name, key, false, key === value)))
}

/** The title together with its version, which tells two cuts of a film apart. */
export const nameOf = (item) => (item.version ? `${item.title} (${item.version})` : item.title)
