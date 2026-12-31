import { t, translatePage } from './language.js'
import { api, clock, connection, ext, everywhere, kindOptions, nameOf, readPosition, siteKey } from './shared.js'

await translatePage()

const $ = (id) => document.getElementById(id)
const say = (text, problem = false) => {
  $('message').textContent = text
  $('message').className = problem ? 'problem' : 'good'
}

let rows = []

const field = (name, value, more = {}) => {
  const input = document.createElement('input')
  input.setAttribute('aria-label', name)
  Object.assign(input, more, { value })
  return input
}

function makeRow(entry, tabIds) {
  const { detection } = entry
  const line = document.createElement('li')
  const keep = document.createElement('input')
  keep.type = 'checkbox'
  keep.checked = detection.kind !== 'link'
  keep.setAttribute('aria-label', t('Save {name}', { name: detection.title }))
  const title = field(t('Title'), detection.title)
  const address = document.createElement('span')
  address.className = 'address muted'
  address.textContent = entry.known ? t('In your library as {name}', { name: nameOf(entry.known) }) : entry.url
  address.title = `${entry.page_title}\n${entry.url}`
  const text = document.createElement('div')
  text.append(title, address)
  const kind = document.createElement('select')
  kind.setAttribute('aria-label', t('Type'))
  kindOptions(kind, detection.kind)
  const season = field(t('Season'), detection.special ? 0 : detection.season || '', { type: 'number', min: '0', title: t('0 for specials'), placeholder: t('S') })
  const episode = field(t('Episode'), detection.episode || '', { type: 'number', min: '0', step: 'any', placeholder: t('E') })
  const showNumbers = () => {
    const episodic = kind.value === 'anime' || kind.value === 'tv'
    season.style.visibility = episode.style.visibility = episodic ? '' : 'hidden'
  }
  const time = document.createElement('span')
  time.className = 'muted'
  text.append(time)
  kind.addEventListener('change', showNumbers)
  showNumbers()
  line.append(keep, text, kind, season, episode)
  return { entry, tabIds, line, keep, title, kind, season, episode, time, numbers: [season.value, episode.value] }
}

/** Where the video of a row is, in whichever of its tabs is furthest. */
async function positionOf({ tabIds }) {
  const all = await Promise.all(tabIds.map((id) => ext.tabs.get(id).then(readPosition, () => ({ position: 0, duration: 0 }))))
  return all.sort((a, b) => b.position - a.position)[0]
}

/** Shows the times that would be saved, and offers the access they need. */
async function showTimes() {
  $('access').hidden = await ext.permissions.contains(everywhere)
  await Promise.all(
    rows.map(async (row) => {
      const { position } = await positionOf(row)
      row.time.textContent = position > 0 ? t('Stopped at {time}', { time: clock(position) }) : ''
    }),
  )
}

$('all-sites').addEventListener('click', async () => {
  if (await ext.permissions.request(everywhere)) await showTimes()
})

$('start').addEventListener('click', async () => {
  if (!(await ext.permissions.request({ permissions: ['tabs'] }))) {
    say(t('The browser only shows tab addresses with your permission. Nothing was read.'), true)
    return
  }
  const to = await connection()
  if (!to) {
    say(t('Connect this browser to KeepTrack first.'), true)
    await ext.runtime.openOptionsPage()
    return
  }
  $('start').disabled = true
  say(t('Reading…'))
  try {
    const byUrl = new Map()
    for (const tab of await ext.tabs.query({})) {
      if (tab.incognito || !siteKey(tab.url ?? '') || tab.url.startsWith(`${to.server}/`)) continue
      const known = byUrl.get(tab.url)
      if (known) known.ids.push(tab.id)
      else byUrl.set(tab.url, { title: tab.title || tab.url, ids: [tab.id] })
    }
    if (byUrl.size === 0) {
      say(t('No web pages are open.'))
      return
    }
    const entries = await api('POST', '/import/parse', { pages: [...byUrl].map(([url, { title }]) => ({ url, title })) })
    rows = entries.map((entry) => makeRow(entry, byUrl.get(entry.url)?.ids ?? []))
    $('tabs').replaceChildren(...rows.map((row) => row.line))
    $('review').hidden = false
    $('start').hidden = true
    void showTimes()
    say(t('{n} pages are open.', { n: rows.length }))
  } catch (error) {
    say(error.message, true)
  } finally {
    $('start').disabled = false
  }
})

$('every').addEventListener('change', () => rows.forEach((row) => (row.keep.checked = $('every').checked)))

async function save(close) {
  const chosen = rows.filter((row) => row.keep.checked)
  if (chosen.length === 0) {
    say(t('Tick at least one page.'), true)
    return
  }
  $('save').disabled = $('save-close').disabled = true
  try {
    const positions = await Promise.all(chosen.map(positionOf))
    const result = await api('POST', '/import/links', {
      entries: chosen.map(({ entry, title, kind, season, episode, numbers }, index) => ({
        ...positions[index],
        page: { url: entry.url, title: entry.page_title },
        title: title.value.trim() === entry.detection.title ? '' : title.value.trim(),
        kind: kind.value === entry.detection.kind ? '' : kind.value,
        season: Number(season.value),
        episode: Number(episode.value),
        special: season.value === '0',
        corrected: season.value !== numbers[0] || episode.value !== numbers[1],
      })),
    })
    if (close && result.skipped === 0) await ext.tabs.remove(chosen.flatMap((row) => row.tabIds))
    rows = rows.filter((row) => !chosen.includes(row))
    chosen.forEach((row) => row.line.remove())
    $('review').hidden = rows.length === 0
    const saved = t('Saved: {added} new, {updated} already in your library.', { added: result.added, updated: result.updated })
    const skipped = result.skipped > 0 ? t('{n} could not be saved, so no tabs were closed.', { n: result.skipped }) : ''
    say(`${saved} ${skipped}`.trim(), result.skipped > 0)
  } catch (error) {
    say(`${error.message} ${t('No tabs were closed.')}`, true)
  } finally {
    $('save').disabled = $('save-close').disabled = false
  }
}
$('save').addEventListener('click', () => void save(false))
$('save-close').addEventListener('click', () => void save(true))
