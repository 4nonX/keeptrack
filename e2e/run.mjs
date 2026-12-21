// Drives the real server, web app and browser extension against a pretend streaming site.
//
//   E2E_DATABASE_URL=postgres://… npm test
//
// The database is emptied first. Screenshots go to e2e/shots.
import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { cpSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:http'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

import { chromium } from 'playwright'

const root = join(import.meta.dirname, '..')
const shots = join(import.meta.dirname, 'shots')
const work = mkdtempSync(join(tmpdir(), 'keeptrack-e2e-'))
const database = process.env.E2E_DATABASE_URL
if (!database) throw new Error('Set E2E_DATABASE_URL to a database that may be emptied.')
rmSync(shots, { recursive: true, force: true })
mkdirSync(shots, { recursive: true })

const children = []
const run = (file, env = {}) => {
  const child = spawn(file, [], { env: { ...process.env, ...env }, stdio: ['ignore', 'pipe', 'inherit'] })
  children.push(child)
  return child
}
const step = async (name, fn) => {
  await fn()
  console.log(`ok  ${name}`)
}
const until = async (what, fn, ms = 15_000) => {
  const end = Date.now() + ms
  for (;;) {
    const value = await fn()
    if (value) return value
    if (Date.now() > end) throw new Error(`Timed out waiting for ${what}`)
    await new Promise((r) => setTimeout(r, 250))
  }
}

let context
const problems = []
try {
  execFileSync('psql', [database, '-qc', 'DROP SCHEMA public CASCADE; CREATE SCHEMA public'], { stdio: 'inherit' })
  execFileSync('go', ['build', '-o', work, './cmd/keeptrack', './e2e/fakes'], { cwd: root, stdio: 'inherit' })
  const fakes = run(join(work, 'fakes'))
  const fakeUrl = await new Promise((resolve) => fakes.stdout.once('data', (d) => resolve(String(d).trim())))
  const port = 18080
  const server = `http://keeptrack.test:${port}`
  const serverEnv = {
    DATABASE_URL: database,
    KEEPTRACK_LISTEN: `:${port}`,
    KEEPTRACK_COVERS_DIR: join(work, 'covers'),
    KEEPTRACK_ALLOW_PRIVATE_ADDRESSES: 'true',
    KEEPTRACK_ANILIST_URL: `${fakeUrl}/anilist`,
    KEEPTRACK_TVMAZE_URL: `${fakeUrl}/tvmaze`,
    KEEPTRACK_CINEMETA_URL: `${fakeUrl}/cinemeta`,
    KEEPTRACK_YOUTUBE_URL: `${fakeUrl}/youtube`,
  }
  let app = run(join(work, 'keeptrack'), serverEnv)
  await until('the server', () => fetch(`http://127.0.0.1:${port}/healthz`).then((r) => r.ok, () => false))

  // A streaming site whose player sits in a frame from another address.
  const video = readFileSync(process.env.E2E_VIDEO ?? join(import.meta.dirname, 'episode.webm'))
  const site = createServer((req, res) => {
    const url = new URL(req.url, 'http://x')
    if (url.pathname === '/video.webm') {
      const [from, to] = (/bytes=(\d+)-(\d*)/.exec(req.headers.range ?? '') ?? [0, 0, '']).slice(1)
      const start = Number(from)
      const end = to ? Number(to) : video.length - 1
      res.writeHead(206, { 'Content-Type': 'video/webm', 'Accept-Ranges': 'bytes', 'Content-Range': `bytes ${start}-${end}/${video.length}` })
      res.end(video.subarray(start, end + 1))
      return
    }
    res.setHeader('Content-Type', 'text/html; charset=utf-8')
    if (url.pathname === '/player') res.end('<body style="margin:0"><video src="/video.webm" muted controls style="width:100%"></video>')
    else if (url.pathname.startsWith('/watch/')) {
      const n = url.searchParams.get('n') ?? '5'
      res.end(`<title>Watch Sousou no Frieren Episode ${n} English Subbed - AnimeSite</title><h1>Sousou no Frieren</h1>
        <iframe src="http://player.cdn.test:${site.address().port}/player" width="800" height="450" allowfullscreen allow="autoplay"></iframe>`)
    } else if (url.pathname === '/odd')
      res.end('<title>Player</title><div class="crumbs"><b class="show-name">Mushishi</b></div><ul class="list"><li>1</li><li class="on">14</li></ul>')
    else res.end(`<title>${url.searchParams.get('t') ?? 'Page'}</title>`)
  })
  await new Promise((resolve) => site.listen(0, '127.0.0.1', resolve))
  const at = (host, path) => `http://${host}:${site.address().port}${path}`

  // Browser tests can't press the permission prompt, so this copy starts with the optional permissions.
  const extension = join(work, 'extension')
  cpSync(join(root, 'extension'), extension, { recursive: true })
  const manifest = JSON.parse(readFileSync(join(extension, 'manifest.json'), 'utf8'))
  manifest.host_permissions = manifest.optional_host_permissions
  manifest.permissions.push(...manifest.optional_permissions)
  delete manifest.optional_host_permissions
  delete manifest.optional_permissions
  writeFileSync(join(extension, 'manifest.json'), JSON.stringify(manifest))
  // It also looks at the video more often, to keep the test short.
  const watcher = readFileSync(join(extension, 'content.js'), 'utf8')
  const quick = watcher.replace('checkEvery = 5', 'checkEvery = 1').replace('reportEvery = 15', 'reportEvery = 3')
  assert.notEqual(quick, watcher)
  writeFileSync(join(extension, 'content.js'), quick)

  context = await chromium.launchPersistentContext(join(work, 'profile'), {
    channel: 'chromium',
    viewport: { width: 1320, height: 860 },
    colorScheme: 'dark',
    args: [`--disable-extensions-except=${extension}`, `--load-extension=${extension}`, '--host-resolver-rules=MAP *.test 127.0.0.1', '--autoplay-policy=no-user-gesture-required'],
    ...(process.env.E2E_BROWSER ? { executablePath: process.env.E2E_BROWSER, channel: undefined } : {}),
  })
  context.setDefaultTimeout(8000)
  const worker = context.serviceWorkers()[0] ?? (await context.waitForEvent('serviceworker'))
  worker.on('console', (m) => problems.push(`extension: ${m.text()}`))
  const extensionUrl = new URL('/', worker.url()).href
  const web = await context.newPage()
  web.on('pageerror', (e) => problems.push(e.message))
  web.on('console', (m) => m.type() === 'error' && problems.push(m.text()))
  const items = () => web.evaluate(() => fetch('/api/v1/items').then((r) => r.json()))
  const find = async (title) => (await items()).find((i) => i.title.startsWith(title))
  const popupFor = async (page) => {
    const id = await worker.evaluate(async (url) => (await chrome.tabs.query({})).find((t) => t.url === url)?.id, page.url())
    const popup = await context.newPage()
    popup.on('pageerror', (e) => problems.push(`popup: ${e.message}`))
    await popup.goto(`${extensionUrl}popup.html?tab=${id}`)
    return popup
  }

  await step('first visit creates the account', async () => {
    await web.goto(server)
    await web.getByLabel('User name').fill('sam')
    await web.getByLabel('Password', { exact: true }).fill('correct horse')
    await web.getByLabel('Repeat password').fill('correct horse')
    await web.getByRole('button', { name: 'Create account' }).click()
    await web.getByRole('heading', { name: 'Your library is empty' }).waitFor()
    await web.screenshot({ path: join(shots, 'empty.png') })
  })

  await step('the extension connects with a code', async () => {
    await web.goto(`${server}/settings`)
    await web.getByRole('button', { name: 'Create code' }).click()
    const code = await web.getByLabel('Connection code').inputValue()
    const options = await context.newPage()
    await options.goto(`${extensionUrl}options.html`)
    await options.getByLabel('Connection code').fill('nonsense')
    await options.getByRole('button', { name: 'Connect' }).click()
    await options.getByText('That is not a connection code').waitFor()
    await options.getByLabel('Connection code').fill(code)
    await options.getByRole('button', { name: 'Connect' }).click()
    await options.getByText(`Connected to ${server}`).waitFor()
    await options.screenshot({ path: join(shots, 'extension-options.png') })
    await options.close()
  })

  let show
  await step('the popup recognises an episode and follows the site', async () => {
    show = await context.newPage()
    await show.goto(at('www.animesite.test', '/watch/frieren?n=5'))
    const popup = await popupFor(show)
    await popup.locator('#save').waitFor()
    assert.equal(await popup.locator('#title').inputValue(), 'Sousou no Frieren')
    assert.equal(await popup.locator('#episode').inputValue(), '5')
    await popup.getByLabel('Follow my progress on animesite.test').check()
    await popup.locator('#add-field').waitFor()
    await popup.setViewportSize({ width: 368, height: 520 })
    await popup.screenshot({ path: join(shots, 'extension-popup.png') })
    await popup.close()
  })

  const play = async (page, from) => {
    const frame = await until('the player', () => page.frames().find((f) => f.url().includes('/player')))
    await frame.evaluate(async (start) => {
      const v = document.querySelector('video')
      if (v.readyState < 1) await new Promise((r) => v.addEventListener('loadedmetadata', r, { once: true }))
      v.currentTime = start
      v.playbackRate = 16
      await v.play()
    }, from)
    return frame
  }

  await step('playing a video in an embedded player saves the resume point', async () => {
    await show.bringToFront()
    const frame = await play(show, 60)
    const item = await until('the resume point', async () => {
      const i = await find('Frieren')
      return i?.position_seconds > 0 ? i : null
    }, 20_000)
    await frame.evaluate(() => document.querySelector('video').pause())
    assert.equal(item.kind, 'anime')
    assert.equal(item.current_episode, 5)
    assert.equal(item.progress_episode, 4)
    assert.equal(item.total_episodes, 28)
  })

  await step('reaching the end marks the episode as watched', async () => {
    const frame = await play(show, 1150)
    await until('episode 5', async () => (await find('Frieren')).progress_episode === 5, 20_000)
    await frame.evaluate(() => document.querySelector('video').pause())
  })

  await step('progress made while the server is down arrives later', async () => {
    app.kill()
    await new Promise((r) => app.once('exit', r))
    await show.goto(at('www.animesite.test', '/watch/frieren?n=6'))
    const frame = await play(show, 1150)
    await until('the unsent report', () => worker.evaluate(async () => (await chrome.storage.local.get('queue')).queue?.some((r) => r.page.url.endsWith('n=6') && r.position / r.duration > 0.85)), 20_000)
    await frame.evaluate(() => document.querySelector('video').pause())
    await show.close()
    app = run(join(work, 'keeptrack'), serverEnv)
    await until('the server', () => fetch(`http://127.0.0.1:${port}/healthz`).then((r) => r.ok, () => false))
    await worker.evaluate(() => chrome.alarms.create('sync', { when: Date.now() + 500, periodInMinutes: 1 })) // instead of waiting for the next minute
    await until('episode 6', async () => (await find('Frieren')).progress_episode === 6).catch(async (error) => {
      throw new Error(`${error.message}: ${await worker.evaluate(async () => JSON.stringify([await chrome.storage.local.get('queue'), await chrome.alarms.getAll()]))}`)
    })
  })

  await step('a site can be taught where its title and episode are', async () => {
    const odd = await context.newPage()
    await odd.goto(at('odd.test', '/odd'))
    for (const [field, target] of [['title', '.show-name'], ['episode', 'li.on']]) {
      const popup = await popupFor(odd)
      await popup.locator('#site').waitFor()
      await odd.bringToFront()
      const closed = popup.waitForEvent('close')
      await popup.locator(`[data-pick=${field}]`).evaluate((b) => b.click())
      await closed
      await odd.bringToFront()
      const box = await odd.locator(target).boundingBox()
      await odd.mouse.click(box.x + 4, box.y + box.height / 2)
      await until('the lesson', async () => (await web.evaluate(() => fetch('/api/v1/site-rules').then((r) => r.json()))).some((r) => r.site === 'odd.test' && r[`${field}_selector`]))
    }
    const popup = await popupFor(odd)
    await popup.locator('#save').waitFor()
    assert.equal(await popup.locator('#title').inputValue(), 'Mushishi')
    await popup.getByLabel('Type').selectOption('anime')
    assert.equal(await popup.locator('#episode').inputValue(), '14')
    await popup.getByRole('button', { name: 'Save', exact: true }).click()
    await popup.getByText('Added “Mushishi”').waitFor()
    await popup.close()
    await odd.close()
  })

  await step('open tabs are saved and closed', async () => {
    for (const [host, title] of [['shows.test', 'Dark S01E02'], ['shows.test', 'Dark S02E01'], ['blog.test', 'A page to read']]) {
      const tab = await context.newPage()
      await tab.goto(at(host, `/p?t=${encodeURIComponent(title)}`))
    }
    const tabs = await context.newPage()
    await tabs.goto(`${extensionUrl}tabs.html`)
    await tabs.getByRole('button', { name: 'Read my open tabs' }).click()
    await tabs.getByText('3 pages are open').waitFor()
    assert.equal(await tabs.getByLabel('Save A page to read').isChecked(), false)
    await tabs.getByLabel('Select all').check()
    await tabs.screenshot({ path: join(shots, 'extension-tabs.png') })
    await tabs.getByRole('button', { name: 'Save and close tabs' }).click()
    await tabs.getByText('Saved: 2 new, 1 already').waitFor()
    await until('closed tabs', () => !context.pages().some((p) => /shows\.test|blog\.test/.test(p.url())))
    await tabs.close()
    await until('the match', async () => (await find('Dark'))?.total_episodes === 5)
  })

  await step('changes appear on other open devices without a reload', async () => {
    await web.goto(server)
    await web.getByRole('heading', { name: 'Continue watching' }).waitFor()
    const dark = await find('Dark')
    const other = await context.newPage()
    await other.goto(`${server}/item/${dark.id}`)
    await other.getByRole('button', { name: 'One episode forward' }).click()
    await other.locator('.stepper').getByText('4 of 5').waitFor()
    await web.locator('.resume', { hasText: 'Dark' }).getByRole('button', { name: 'Watched 2' }).waitFor()
    await other.close()
  })

  await step('titles can be found, added, matched and edited', async () => {
    await web.goto(`${server}/add`)
    await web.getByLabel('Title or web address').fill('The Matrix')
    await web.getByRole('button', { name: 'Search' }).click()
    await web.locator('.hits li', { hasText: '1999' }).getByRole('button', { name: 'Plan' }).click()
    await web.getByRole('heading', { name: 'The Matrix' }).waitFor()
    await web.getByRole('button', { name: '9 of 10' }).click()
    await until('the rating', async () => (await find('The Matrix')).rating === 9)
    await web.getByLabel('Tags').fill('classic, classic, rewatch')
    await web.getByLabel('Tags').blur()
    await until('the tags', async () => (await find('The Matrix')).tags.length === 2)
    await web.goto(`${server}/add?text=${encodeURIComponent('look at https://youtu.be/dQw4w9WgXcQ')}`) // shared from a phone
    await web.getByRole('heading', { name: 'A long talk' }).waitFor()
    await until('all covers', async () => (await items()).filter((i) => i.kind !== 'link').every((i) => i.cover))
  })

  await step('every page renders in both themes and on a phone', async () => {
    const id = (await find('Dark')).id
    for (const [name, path] of [['watch', '/'], ['library', '/library'], ['item', `/item/${id}`], ['import', '/import'], ['settings', '/settings']]) {
      await web.setViewportSize({ width: 1320, height: 860 })
      await web.emulateMedia({ colorScheme: 'dark' })
      await web.goto(server + path)
      await web.locator('main h1').first().waitFor({ state: 'attached' })
      await web.waitForLoadState('load')
      await web.waitForTimeout(400)
      await web.screenshot({ path: join(shots, `${name}.png`) })
      await web.setViewportSize({ width: 390, height: 844 })
      await web.emulateMedia({ colorScheme: 'light' })
      await web.waitForTimeout(150)
      const overflow = await web.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
      assert.equal(overflow, 0, `${path} scrolls sideways on a phone`)
      await web.screenshot({ path: join(shots, `${name}-phone.png`) })
    }
  })

  assert.deepEqual(problems.filter((p) => !/ERR_CONNECTION|Failed to fetch|ERR_INCOMPLETE/.test(p)), [], 'the web app logged errors')
  console.log('All steps passed.')
} catch (error) {
  console.error(error, problems)
  process.exitCode = 1
} finally {
  await context?.close()
  for (const child of children) child.kill('SIGINT')
  rmSync(work, { recursive: true, force: true })
}
process.exit()
