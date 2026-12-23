import { api, clock, connection, ext, everywhere, kindOptions, nameOf, readPosition, siteKey } from './shared.js'

const $ = (id) => document.getElementById(id)
const say = (text, problem = false) => {
  $('message').textContent = text
  $('message').className = problem ? 'problem' : 'good'
}

let rows = []

const field = (name, value, wide) => {
  const input = document.createElement('input')
  input.setAttribute('aria-label', name)
  input.value = value
  if (!wide) {
    input.type = 'number'
    input.min = '0'
    if (name === 'Season') input.title = '0 for specials'
    else input.step = 'any'
    input.placeholder = name === 'Season' ? 'S' : 'E'
  }
  return input
}

function makeRow(entry, tabIds) {
  const { detection } = entry
  const line = document.createElement('li')
  const keep = document.createElement('input')
  keep.type = 'checkbox'
  keep.checked = detection.kind !== 'link'
  keep.setAttribute('aria-label', `Save ${detection.title}`)
  const title = field('Title', detection.title, true)
  const address = document.createElement('span')
  address.className = 'address muted'
  address.textContent = entry.known ? `In your library as ${nameOf(entry.known)}` : entry.url
  address.title = `${entry.page_title}\n${entry.url}`
  const text = document.createElement('div')
  text.append(title, address)
  const kind = document.createElement('select')
  kind.setAttribute('aria-label', 'Type')
  kindOptions(kind, detection.kind)
  const season = field('Season', detection.special ? 0 : detection.season || '')
  const episode = field('Episode', detection.episode || '')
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
      row.time.textContent = position > 0 ? `Stopped at ${clock(position)}` : ''
    }),
  )
}

$('all-sites').addEventListener('click', async () => {
  if (await ext.permissions.request(everywhere)) await showTimes()
})

$('start').addEventListener('click', async () => {
  if (!(await ext.permissions.request({ permissions: ['tabs'] }))) {
    say('The browser only shows tab addresses with your permission. Nothing was read.', true)
    return
  }
  const to = await connection()
  if (!to) {
    say('Connect this browser to KeepTrack first.', true)
    await ext.runtime.openOptionsPage()
    return
  }
  $('start').disabled = true
  say('Reading…')
  try {
    const byUrl = new Map()
    for (const tab of await ext.tabs.query({})) {
      if (tab.incognito || !siteKey(tab.url ?? '') || tab.url.startsWith(`${to.server}/`)) continue
      const known = byUrl.get(tab.url)
      if (known) known.ids.push(tab.id)
      else byUrl.set(tab.url, { title: tab.title || tab.url, ids: [tab.id] })
    }
    if (byUrl.size === 0) {
      say('No web pages are open.')
      return
    }
    const entries = await api('POST', '/import/parse', { pages: [...byUrl].map(([url, { title }]) => ({ url, title })) })
    rows = entries.map((entry) => makeRow(entry, byUrl.get(entry.url)?.ids ?? []))
    $('tabs').replaceChildren(...rows.map((row) => row.line))
    $('review').hidden = false
    $('start').hidden = true
    void showTimes()
    say(`${rows.length} ${rows.length === 1 ? 'page is' : 'pages are'} open.`)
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
    say('Tick at least one page.', true)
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
    const skipped = result.skipped ? ` ${result.skipped} could not be saved, so no tabs were closed.` : ''
    say(`Saved: ${result.added} new, ${result.updated} already in your library.${skipped}`, result.skipped > 0)
  } catch (error) {
    say(`${error.message} No tabs were closed.`, true)
  } finally {
    $('save').disabled = $('save-close').disabled = false
  }
}
$('save').addEventListener('click', () => void save(false))
$('save-close').addEventListener('click', () => void save(true))
