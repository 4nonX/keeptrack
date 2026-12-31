// Drives the real server, web app and browser extension against a pretend streaming site.
//
//   E2E_DATABASE_URL=postgres://… npm test
//
// The database is emptied first. Screenshots go to e2e/shots.
import assert from 'node:assert/strict'
import { cpSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'

import { chromium } from 'playwright'

import { at, cleanUp, fakeUrl, installed, port, root, server, setupCode, startServer, step, stopServer, testExtension, until, work } from './stage.mjs'

const shots = join(import.meta.dirname, 'shots')
rmSync(shots, { recursive: true, force: true })
mkdirSync(shots, { recursive: true })

let context
const problems = []
try {
  const extension = testExtension()
  const newer = join(work, 'unpacked-again') // where a later version of the extension goes
  context = await chromium.launchPersistentContext(join(work, 'profile'), {
    channel: 'chromium',
    viewport: { width: 1320, height: 860 },
    colorScheme: 'dark',
    args: [`--disable-extensions-except=${extension},${newer}`, '--enable-unsafe-extension-debugging', `--load-extension=${extension}`, '--host-resolver-rules=MAP *.test 127.0.0.1', '--autoplay-policy=no-user-gesture-required'],
    ...(process.env.E2E_BROWSER ? { executablePath: process.env.E2E_BROWSER, channel: undefined } : {}),
  })
  context.setDefaultTimeout(8000)
  const worker = await installed(context)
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
    await web.getByLabel('Setup code').fill(await setupCode())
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
    assert.equal(await options.getByLabel('Connection code').isVisible(), false, 'a connected browser is asked for a code')
    await options.getByText(`KeepTrack extension ${JSON.parse(readFileSync(join(extension, 'manifest.json'), 'utf8')).version}`).waitFor()
    await options.screenshot({ path: join(shots, 'extension-options.png'), fullPage: true })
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
    // It is on from the start, but only for titles in the library.
    assert.ok(await popup.getByLabel('Follow my progress on animesite.test').isChecked())
    assert.equal(await popup.getByLabel('Add new titles by itself').isChecked(), false)
    await popup.getByLabel('Add new titles by itself').check()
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

  const playerOf = (page) => until('the player', () => page.frames().find((f) => f.url().includes('/player')))
  const timeOf = async (page) => (await playerOf(page)).evaluate(() => Math.floor(document.querySelector('video').currentTime))
  const saved = async (seconds) => (await find('Frieren')).position_seconds === seconds

  await step('pausing saves the exact second', async () => {
    const frame = await play(show, 400)
    await show.waitForTimeout(4000)
    await frame.evaluate(() => document.querySelector('video').pause())
    const stopped = await timeOf(show)
    await until(`second ${stopped}`, () => saved(stopped), 3000)
  })

  await step('a resume link jumps to that second, and closing the tab saves the new one', async () => {
    await web.goto(server)
    const stopped = (await find('Frieren')).position_seconds
    const label = `Resume at ${Math.floor(stopped / 60)}:${String(stopped % 60).padStart(2, '0')}`
    const [resumed] = await Promise.all([context.waitForEvent('page'), web.getByRole('link', { name: label }).click()])
    await until('the jump', async () => (await timeOf(resumed)) === stopped)
    assert.ok(!resumed.url().includes('keeptrack-t'))
    const frame = await playerOf(resumed)
    // Some players go back to the start once they are ready.
    await frame.evaluate(async () => {
      const v = document.querySelector('video')
      v.currentTime = 0
      await v.play()
    })
    await until('the second jump', async () => (await timeOf(resumed)) >= stopped + 3)
    await resumed.waitForTimeout(2500)
    const left = await timeOf(resumed)
    const address = resumed.url()
    await worker.evaluate(async (url) => chrome.tabs.remove(Math.max(...(await chrome.tabs.query({ url: '*://www.animesite.test/*' })).filter((t) => t.url === url).map((t) => t.id))), address)
    await until(`second ${left} or the next`, async () => (await saved(left)) || (await saved(left + 1)), 4000)
  })

  /** Plays a few seconds of a video inside web components, and returns the second it was paused at. */
  const playHidden = async (page, from) => {
    const frame = await until('the player', () => page.frames().find((f) => f.url().includes('/component')))
    return frame.evaluate(async (start) => {
      const v = document.querySelector('x-video').shadowRoot.querySelector('video')
      if (v.readyState < 1) await new Promise((r) => v.addEventListener('loadedmetadata', r, { once: true }))
      v.currentTime = start
      await v.play()
      await new Promise((r) => setTimeout(r, 3500))
      v.pause()
      return Math.floor(v.currentTime)
    }, from)
  }

  await step('a pause soon after the start counts, also inside web components', async () => {
    const page = await context.newPage()
    await page.goto(at('www.miruro.test', '/hidden/abc/mushishi?ep=7&audio=sub'))
    const popup = await popupFor(page)
    await popup.locator('#save').waitFor()
    assert.deepEqual([await popup.locator('#title').inputValue(), await popup.locator('#episode').inputValue()], ['Mushishi', '7'])
    await popup.getByLabel('Add new titles by itself').check()
    await popup.close()
    await page.bringToFront()
    const stopped = await playHidden(page, 700)
    assert.ok(stopped < 710)
    const item = await until(`second ${stopped}`, async () => {
      const i = await find('Mushishi')
      return i?.position_seconds === stopped ? i : null
    }, 4000)
    assert.equal(item.current_episode, 7)
    await page.close()
    await web.evaluate((id) => fetch(`/api/v1/items/${id}`, { method: 'DELETE' }), item.id) // a later step adds it again
  })

  await step('a pause counts even before KeepTrack first looked at the video', async () => {
    const page = await context.newPage()
    await page.goto(at('www.miruro.test', '/hidden/late/mushishi?ep=3'))
    const frame = await until('the player', () => page.frames().find((f) => f.url().includes('/component')))
    const stopped = await frame.evaluate(async () => {
      show()
      const v = document.querySelector('x-video').shadowRoot.querySelector('video')
      await new Promise((r) => v.addEventListener('loadedmetadata', r, { once: true }))
      v.currentTime = 500
      await v.play()
      await new Promise((r) => setTimeout(r, 400))
      v.pause()
      return Math.floor(v.currentTime)
    })
    const item = await until(`second ${stopped}`, async () => {
      const i = await find('Mushishi')
      return i?.position_seconds === stopped ? i : null
    }, 5000)
    assert.equal(item.current_episode, 3)
    await page.close()
    await web.evaluate((id) => fetch(`/api/v1/items/${id}`, { method: 'DELETE' }), item.id)
  })

  await step('a player that KeepTrack may not see is pointed out, and is followed once it is allowed', async () => {
    const few = testExtension()
    const other = await chromium.launchPersistentContext(join(work, 'few-profile'), {
      channel: 'chromium',
      args: [`--disable-extensions-except=${few}`, `--load-extension=${few}`, '--host-resolver-rules=MAP *.test 127.0.0.1', '--autoplay-policy=no-user-gesture-required'],
      ...(process.env.E2E_BROWSER ? { executablePath: process.env.E2E_BROWSER, channel: undefined } : {}),
    })
    try {
      other.setDefaultTimeout(8000)
      const background = await installed(other)
      const home = new URL('/', background.url()).href
      // The browser's own page for extensions can take away and give access, as a person could there.
      const settings = await other.newPage()
      await settings.goto('chrome://extensions')
      const access = (name, value) =>
        settings.evaluate(([id, call, what]) => (call === 'limit' ? chrome.developerPrivate.updateExtensionConfiguration({ extensionId: id, hostAccess: 'ON_SPECIFIC_SITES' }) : chrome.developerPrivate.addHostPermission(id, what)), [new URL(home).hostname, name, value])
      await access('limit')
      await access('allow', 'http://keeptrack.test/*')
      await access('allow', 'http://*.miruro.test/*')
      const token = await web.evaluate(() => fetch('/api/v1/tokens', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"name":"few"}' }).then((r) => r.json()))
      const own = await other.newPage()
      await own.goto(`${home}options.html`)
      await own.getByLabel('Connection code').fill(`${server}/#keeptrack=${token.token}`)
      await own.getByRole('button', { name: 'Connect' }).click()
      await own.getByText(`Connected to ${server}`).waitFor()
      const page = await other.newPage()
      await page.goto(at('www.miruro.test', '/hidden/abc/mushishi?ep=7'))
      const tab = await own.evaluate(async (url) => (await chrome.tabs.query({})).find((t) => t.url === url).id, page.url())
      await own.goto(`${home}popup.html?tab=${tab}`)
      await own.locator('#player-name', { hasText: 'player.cdn.test' }).waitFor()
      await own.evaluate(async () => {
        await chrome.storage.local.set({ sites: { 'miruro.test': { add: true } } })
        await chrome.runtime.sendMessage({ type: 'finish-following' })
      })
      await until('the sign on the button', () => own.evaluate((id) => chrome.action.getBadgeText({ tabId: id }).then((t) => t === '!'), tab))
      assert.match(await own.evaluate((id) => chrome.action.getTitle({ tabId: id }), tab), /player\.cdn\.test/)
      await own.goto(`${home}tabs.html`)
      await own.getByRole('button', { name: 'Read my open tabs' }).click()
      await own.getByRole('button', { name: 'Allow all sites' }).waitFor()
      assert.equal(await own.getByLabel('Episode').inputValue(), '7')
      await own.screenshot({ path: join(shots, 'extension-tabs-access.png') })

      // Once it is allowed, the page that is already open is followed.
      await access('allow', 'http://player.cdn.test/*')
      await until('the sign to go away', () => own.evaluate((id) => chrome.action.getBadgeText({ tabId: id }).then((t) => t === ''), tab))
      await page.bringToFront()
      const stopped = await playHidden(page, 300)
      await until(`second ${stopped}`, async () => (await find('Mushishi'))?.position_seconds === stopped, 4000)

      // After an update of the extension, the open page is followed without a reload.
      await settings.evaluate(() => chrome.developerPrivate.updateProfileConfiguration({ inDeveloperMode: true })) // or an unpacked extension stays off
      await own.evaluate(() => setTimeout(() => chrome.runtime.reload(), 0))
      await page.waitForTimeout(1000)
      const sites = await other.newPage()
      await until('the new copy', () => sites.goto(`${home}options.html`).then(() => sites.evaluate(() => Boolean(chrome.runtime?.id)), () => false))
      await page.waitForTimeout(1500)
      await page.bringToFront()
      const later = await playHidden(page, 500)
      await until(`second ${later}`, async () => (await find('Mushishi'))?.position_seconds === later, 4000)

      // A single site can be turned on again, whether or not all the others are on.
      for (const all of [true, false]) {
        await sites.evaluate((followAll) => chrome.storage.local.set({ followAll, sites: { 'miruro.test': { off: true } } }), all)
        await sites.reload()
        await sites.getByText('miruro.test (off)').waitFor()
        await sites.getByRole('button', { name: 'Turn on again' }).click()
        await sites.getByText('miruro.test (off)').waitFor({ state: 'detached' })
        assert.equal(await sites.getByText('miruro.test', { exact: true }).count(), all ? 0 : 1)
      }
      const item = await find('Mushishi')
      await web.evaluate((id) => fetch(`/api/v1/items/${id}`, { method: 'DELETE' }), item.id)
    } finally {
      await other.close()
    }
  })

  await step('a watched episode that is started again can be resumed, also in a browser that does not follow the site yet', async () => {
    const call = (path, options) => web.evaluate(([to, what]) => fetch(to, what).then((r) => r.status), [path, options])
    const page = await context.newPage()
    await page.goto(at('www.miruro.test', '/hidden/abc/mushishi?ep=7'))
    const first = await playHidden(page, 200)
    const item = await until('the episode', async () => ((i) => (i?.position_seconds === first ? i : null))(await find('Mushishi')))
    await call(`/api/v1/items/${item.id}`, { method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: '{"progress_episode":7}' })
    assert.equal((await find('Mushishi')).resume_url, '')
    const stopped = await playHidden(page, 280)
    await until(`second ${stopped}`, async () => (await find('Mushishi'))?.position_seconds === stopped)
    await page.close()

    await worker.evaluate(() => chrome.storage.local.set({ sites: { 'miruro.test': { off: true } } }))
    await web.goto(server)
    const label = `Resume at ${Math.floor(stopped / 60)}:${String(stopped % 60).padStart(2, '0')}`
    const [asked] = await Promise.all([context.waitForEvent('page'), web.getByRole('link', { name: label }).click()])
    await asked.getByText('miruro.test').waitFor()
    await asked.screenshot({ path: join(shots, 'extension-resume.png') })
    await asked.getByRole('button', { name: 'Allow, follow this site and continue' }).click()
    await asked.waitForURL(/mushishi/)
    const place = async (tab) => {
      const frame = tab.frames().find((f) => f.url().includes('/component'))
      return frame ? frame.evaluate(() => Math.floor(document.querySelector('x-video').shadowRoot.querySelector('video').currentTime)) : -1
    }
    await until('the jump', async () => (await place(asked)) === stopped)
    await asked.close()
    // From now on nothing is asked.
    const [direct] = await Promise.all([context.waitForEvent('page'), web.getByRole('link', { name: label }).click()])
    await until('the second jump', async () => direct.url().includes('mushishi') && (await place(direct)) === stopped)
    await direct.close()
    await call(`/api/v1/items/${item.id}`, { method: 'DELETE' })
    await worker.evaluate(() => chrome.storage.local.set({ sites: { 'animesite.test': { add: true }, 'miruro.test': { add: true } } }))
  })

  await step('any site is followed for titles in the library, however it plays its video, and continues at the saved time', async () => {
    const send = (path, method, body) => web.evaluate(([to, how, what]) => fetch(to, { method: how, headers: { 'Content-Type': 'application/json' }, body: what && JSON.stringify(what) }).then((r) => r.status), [path, method, body])
    const start = async (page, from) => {
      const frame = await until('the player', async () => {
        for (const f of page.frames()) if (await f.evaluate(() => globalThis.player?.readyState > 0).catch(() => false)) return f
      })
      return frame.evaluate(async (second) => {
        if (second) player.currentTime = second
        await player.play()
      }, from)
    }
    const place = async (page) => {
      for (const f of page.frames()) {
        const second = await f.evaluate(() => (globalThis.player ? Math.floor(player.currentTime) : -1)).catch(() => -1)
        if (second >= 0) return second
      }
      return -1
    }
    const stop = async (page) => {
      for (const f of page.frames()) await f.evaluate(() => globalThis.player?.pause())
      return place(page)
    }
    const title = 'Mushishi'
    // The page names only the show. The episode comes from the browser's media controls.
    await send('/api/v1/capture', 'POST', { mode: 'save', kind: 'anime', title, page: { url: at('named.test', '/any/named/mushishi'), title } })
    const named = await context.newPage()
    await named.goto(at('named.test', '/any/named/mushishi'))
    await start(named, 900)
    await named.waitForTimeout(3500)
    const left = await stop(named)
    const known = await until(`named: second ${left}`, async () => ((i) => (i?.position_seconds === left ? i : null))(await find(title)), 5000)
    assert.equal(known.current_episode, 9)
    await named.close()
    await send(`/api/v1/items/${known.id}`, 'DELETE')
    for (const way of ['closed', 'loose', 'inline', 'tidy', 'jumpy']) {
      const address = at(`${way}.test`, `/any/${way}/mushishi?t=${title}&ep=4`)
      const page = await context.newPage()
      // Nothing is saved for a title that is not in the library.
      await page.goto(address)
      if (way === 'closed') {
        await start(page, 640)
        await page.waitForTimeout(3500)
        await stop(page)
        await page.waitForTimeout(700)
        assert.equal(await find(title), undefined)
      }
      await send('/api/v1/capture', 'POST', { mode: 'save', kind: 'anime', title, page: { url: address, title: `${title} Episode 4` } })
      await start(page, 800)
      await page.waitForTimeout(3500)
      const stopped = await stop(page)
      const item = await until(`${way}: second ${stopped}`, async () => ((i) => (i?.position_seconds === stopped ? i : null))(await find(title)), 5000)
      assert.equal(item.current_episode, 4)
      await page.close()

      await web.goto(server)
      const label = `Resume at ${Math.floor(stopped / 60)}:${String(stopped % 60).padStart(2, '0')}`
      const [resumed] = await Promise.all([context.waitForEvent('page'), web.getByRole('link', { name: label }).click()])
      await start(resumed, 0)
      await resumed.waitForTimeout(5000)
      const now = await place(resumed)
      assert.ok(now >= stopped && now < stopped + 12, `${way}: continued at ${now} instead of ${stopped}`)
      await resumed.close()
      await send(`/api/v1/items/${item.id}`, 'DELETE')
    }
  })

  await step('reaching the end marks the episode as watched', async () => {
    const frame = await play(show, 1150)
    await until('episode 5', async () => (await find('Frieren')).progress_episode === 5, 20_000)
    await frame.evaluate(() => document.querySelector('video').pause())
  })

  await step('progress made while the server is down arrives later', async () => {
    await stopServer()
    await show.goto(at('www.animesite.test', '/watch/frieren?n=6'))
    const frame = await play(show, 1150)
    await until('the unsent report', () => worker.evaluate(async () => (await chrome.storage.local.get('queue')).queue?.some((r) => r.page.url.endsWith('n=6') && r.at > 0 && r.position / r.duration > 0.85)), 20_000)
    await frame.evaluate(() => document.querySelector('video').pause())
    await show.close()
    await startServer()
    await worker.evaluate(() => chrome.alarms.create('sync', { when: Date.now() + 500, periodInMinutes: 1 })) // instead of waiting for the next minute
    await until('episode 6', async () => (await find('Frieren')).progress_episode === 6).catch(async (error) => {
      throw new Error(`${error.message}: ${await worker.evaluate(async () => JSON.stringify([await chrome.storage.local.get('queue'), await chrome.alarms.getAll()]))}`)
    })
  })

  await step('a report that waited does not replace newer progress', async () => {
    const before = await find('Frieren')
    await worker.evaluate(
      (url) => chrome.storage.local.set({ queue: [{ at: Date.now() - 3_600_000, mode: 'auto', create: false, position: 300, duration: 1200, page: { url, title: 'Sousou no Frieren Episode 2' } }] }),
      at('www.animesite.test', '/watch/frieren?n=2'),
    )
    await worker.evaluate(() => chrome.alarms.create('sync', { when: Date.now() + 500, periodInMinutes: 1 }))
    await until('the report to be sent', () => worker.evaluate(async () => (await chrome.storage.local.get('queue')).queue.length === 0))
    const now = await find('Frieren')
    for (const key of ['progress_episode', 'current_episode', 'position_seconds', 'resume_url', 'last_watched_at']) assert.equal(now[key], before[key], key)
    const { history } = await web.evaluate((id) => fetch(`/api/v1/items/${id}`).then((r) => r.json()), now.id)
    assert.ok(history.some((h) => h.episode === 2 && h.position_seconds === 300), 'the report was lost')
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
    // This one never played long enough to be followed, but its video is not at the start.
    const halfway = await context.newPage()
    await halfway.goto(at('www.animesite.test', '/watch/frieren?n=7'))
    await (await playerOf(halfway)).evaluate(() => (document.querySelector('video').currentTime = 600))
    const tabs = await context.newPage()
    await tabs.goto(`${extensionUrl}tabs.html`)
    await tabs.getByRole('button', { name: 'Read my open tabs' }).click()
    await tabs.getByText('4 pages are open').waitFor()
    await tabs.getByText('Stopped at 10:00').waitFor()
    assert.equal(await tabs.locator('#access').isVisible(), false)
    assert.equal(await tabs.getByLabel('Save A page to read').isChecked(), false)
    await tabs.getByLabel('Select all').check()
    await tabs.screenshot({ path: join(shots, 'extension-tabs.png') })
    await tabs.getByRole('button', { name: 'Save and close tabs' }).click()
    await tabs.getByText('Saved: 2 new, 2 already').waitFor()
    await until('closed tabs', () => !context.pages().some((p) => /shows\.test|blog\.test|n=7/.test(p.url())))
    await tabs.close()
    const frieren = await find('Frieren')
    assert.deepEqual([frieren.current_episode, frieren.position_seconds], [7, 600])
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
    // The bookmark for browsers without extensions.
    await web.goto(`${server}/settings`)
    const bookmark = await web.getByRole('link', { name: 'Save to KeepTrack' }).getAttribute('href')
    const plain = await context.newPage()
    await plain.goto(at('noext.test', '/p?t=' + encodeURIComponent('Hero Story Episode 9')))
    const [opened] = await Promise.all([context.waitForEvent('page'), plain.evaluate((code) => (0, eval)(decodeURIComponent(code.replace('javascript:', ''))), bookmark)])
    await opened.getByRole('heading', { name: 'Hero Story' }).waitFor()
    assert.equal((await find('Hero Story')).current_episode, 9)
    await opened.close()
    // With a player on the page it saves the time as well, and later jumps there.
    const click = (page) => page.evaluate((code) => (0, eval)(decodeURIComponent(code.replace('javascript:', ''))), bookmark)
    const seek = (page, to) => page.evaluate((time) => (document.querySelector('video').currentTime = time), to)
    const ready = (page) => page.waitForFunction(() => document.querySelector('video').duration > 0)
    await plain.goto(at('noext.test', '/player'))
    await ready(plain)
    await seek(plain, 200)
    const [kept] = await Promise.all([context.waitForEvent('page'), click(plain)])
    const resume = kept.getByRole('link', { name: 'Resume at 3:20' }).first()
    const address = await resume.getAttribute('href')
    await plain.goto('about:blank')
    await plain.goto(address)
    await ready(plain)
    await click(plain)
    assert.equal(await plain.evaluate(() => document.querySelector('video').currentTime), 200)
    assert.ok(!plain.url().includes('#'))
    await kept.close()
    await plain.close()
    await until('all covers', async () => (await items()).filter((i) => i.kind !== 'link').every((i) => i.cover))
  })

  await step('every site is listed with its front page and its titles', async () => {
    await web.goto(`${server}/sites`)
    const row = (name) => web.locator('.sites li', { has: web.getByRole('link', { name, exact: true }) })
    assert.equal(await row('youtube.com').getByRole('link', { name: 'youtube.com' }).getAttribute('href'), 'https://www.youtube.com/')
    const home = await row('shows.test').getByRole('link', { name: 'shows.test' }).getAttribute('href')
    assert.equal(home, at('shows.test', '/'))
    const names = () => web.locator('.site-home').allInnerTexts()
    const all = await names()
    assert.equal(new Set(all).size, all.length)
    await web.getByLabel('Sort by').selectOption('name')
    assert.deepEqual((await names()).map((n) => n.trim()), all.map((n) => n.trim()).sort((a, b) => a.localeCompare(b)))
    await web.getByLabel('Filter').fill('shows')
    assert.equal((await names()).length, 1)
    await row('shows.test').getByRole('link', { name: '1 title', exact: true }).click()
    await web.locator('.poster', { hasText: 'Dark' }).waitFor()
    assert.equal(await web.locator('.poster').count(), 1)
    assert.equal(await web.getByLabel('Site').inputValue(), 'shows.test')
  })

  await step('new ratings go to Letterboxd through its own import page', async () => {
    const imported = (list) => fetch(`${fakeUrl}/imported/${list}`).then((r) => r.text())
    await web.goto(`${server}/connections`)
    const films = web.getByRole('region', { name: 'Letterboxd', exact: true })
    await films.getByLabel('User name or profile address').fill('sam')
    await films.getByRole('button', { name: 'Follow' }).click()
    await films.getByText('Letterboxd has everything from here.').waitFor()
    const matrix = await find('The Matrix')
    await web.evaluate((id) => fetch(`/api/v1/items/${id}`, { method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: '{"rating":4}' }), matrix.id)
    await web.evaluate(() =>
      fetch('/api/v1/capture', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ page: { url: 'https://films.test/later', title: 'x' }, mode: 'save', kind: 'movie', title: 'Some Later Film', status: 'planned' }) }),
    )
    await films.getByText('1 film and 1 planned film').waitFor()
    await web.screenshot({ path: join(shots, 'send.png') })

    const send = async (name) => {
      const popup = await popupFor(web)
      const button = popup.getByRole('button', { name })
      await button.waitFor()
      if (name.includes('1 film')) await popup.screenshot({ path: join(shots, 'send-popup.png') })
      const opened = context.waitForEvent('page')
      await button.evaluate((b) => b.click())
      return opened
    }
    const site = await send('Send 1 film to Letterboxd')
    await site.getByText('KeepTrack put 1 title into this form').waitFor()
    await site.locator('output').getByText('keeptrack-films.csv').waitFor() // the page noticed the file
    await site.getByRole('button', { name: 'Import' }).click()
    await site.getByText('Imported.').waitFor()
    assert.match(await imported('films'), /\n603,tt0133093,The Matrix,1999,4,2026-12-01,/)
    await site.close()

    const list = await send('Send 1 planned film to Letterboxd')
    await list.getByText('KeepTrack has 1 title ready').waitFor()
    await list.getByRole('button', { name: 'Import films' }).click()
    await list.getByText('KeepTrack put 1 title into this form').waitFor()
    await list.getByRole('button', { name: 'Import', exact: true }).click()
    await list.getByText('Imported.').waitFor()
    assert.match(await imported('watchlist'), /Some Later Film/)
    await list.close()
    await films.getByText('Letterboxd has everything from here.').waitFor()
    await films.getByRole('button', { name: 'Offer again' }).first().click()
    await films.getByText('1 film can go to Letterboxd').waitFor()
  })

  await step('books are read, not watched', async () => {
    const words = () => web.getByLabel('Status', { exact: true }).locator('option').allTextContents()
    await web.goto(`${server}/library`)
    await web.locator('.poster').first().waitFor()
    assert.ok((await words()).includes('Watching'))
    const page = at('books.test', '/p?t=' + encodeURIComponent('Some Quiet Book'))
    await web.evaluate(
      (url) => fetch('/api/v1/capture', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ page: { url, title: 'Some Quiet Book' }, mode: 'save', kind: 'book', title: 'Some Quiet Book', status: 'watching' }) }),
      page,
    )
    const book = await until('the book', () => find('Some Quiet Book'))
    await web.evaluate((id) => fetch(`/api/v1/items/${id}`, { method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: '{"progress_episode":12}' }), book.id)
    await web.reload()
    await web.getByRole('button', { name: /^Books/ }).waitFor()
    assert.ok((await words()).includes('Watching or reading'))
    await web.getByRole('button', { name: /^Books/ }).click()
    await until('the book words', async () => (await words()).join() === 'Any status,Reading,Want to read,Paused,Read,Did not finish,Favorites', 3000)
    await web.getByRole('button', { name: /^TV shows/ }).click()
    await until('the usual words', async () => (await words()).includes('Watching'), 3000)
    await web.goto(server)
    await web.getByRole('heading', { name: 'Continue watching and reading' }).waitFor()
    const tab = await context.newPage()
    await tab.goto(page)
    const popup = await popupFor(tab)
    await popup.getByText('In your library: Some Quiet Book, page 12').waitFor()
    await popup.getByLabel('Type').selectOption('book')
    await popup.getByRole('button', { name: 'Read', exact: true }).waitFor()
    await popup.close()
    await tab.close()
  })

  await step('a corrected episode number is remembered for the site, until it is forgotten', async () => {
    const page = await context.newPage()
    await page.goto(at('counts.test', '/p?t=' + encodeURIComponent('Dark S04E11')))
    const popup = await popupFor(page)
    await popup.locator('#save').waitFor()
    assert.deepEqual([await popup.locator('#season').inputValue(), await popup.locator('#episode').inputValue()], ['4', '11'])
    assert.equal(await popup.locator('#learn').isVisible(), false)
    await popup.locator('#season').fill('2')
    await popup.locator('#episode').fill('1')
    await popup.locator('#learn').waitFor()
    await popup.setViewportSize({ width: 368, height: 520 })
    await popup.screenshot({ path: join(shots, 'extension-corrected.png') })
    await popup.getByRole('button', { name: 'Save', exact: true }).click()
    await popup.getByText('Updated “Dark”').waitFor()
    await popup.close()
    await page.goto(at('counts.test', '/p?t=' + encodeURIComponent('Dark S04E12')))
    const numbers = async () => {
      const next = await popupFor(page)
      await next.locator('#save').waitFor()
      const seen = [await next.locator('#season').inputValue(), await next.locator('#episode').inputValue()]
      await next.close()
      return seen
    }
    assert.deepEqual(await numbers(), ['2', '2'])
    await web.goto(`${server}/item/${(await find('Dark')).id}`)
    await web.getByText('Season 4, episode 11 there is season 2, episode 1 here, and so on').waitFor()
    await web.screenshot({ path: join(shots, 'numbering.png'), fullPage: true })
    await web.getByRole('button', { name: 'Forget the correction for counts.test' }).click()
    await web.getByRole('heading', { name: 'Episode numbers' }).waitFor({ state: 'detached' })
    assert.deepEqual(await numbers(), ['4', '12'])
    await page.close()
  })

  await step('specials and half episodes leave the seasons alone', async () => {
    const before = await find('Dark')
    const page = await context.newPage()
    await page.goto(at('shows.test', '/p?t=' + encodeURIComponent('Dark S00E03')))
    let popup = await popupFor(page)
    await popup.locator('#save').waitFor()
    assert.deepEqual([await popup.locator('#season').inputValue(), await popup.locator('#episode').inputValue()], ['0', '3'])
    await popup.getByRole('button', { name: 'Watched' }).click()
    await popup.getByText('Updated “Dark”').waitFor()
    await popup.close()
    const after = await find('Dark')
    assert.deepEqual([after.progress_season, after.progress_episode, after.link_episode], [before.progress_season, before.progress_episode, before.link_episode])
    await web.goto(`${server}/item/${after.id}`)
    await web.locator('.history li', { hasText: 'Special 3' }).waitFor()
    await page.goto(at('www.animesite.test', '/p?t=' + encodeURIComponent('Sousou no Frieren Episode 12.5')))
    popup = await popupFor(page)
    await popup.locator('#save').waitFor()
    assert.equal(await popup.locator('#episode').inputValue(), '12.5')
    await popup.getByRole('button', { name: 'Watched' }).click()
    await popup.getByText('Updated “').waitFor()
    await popup.close()
    await page.close()
    const frieren = await find('Frieren')
    assert.deepEqual([frieren.progress_episode, frieren.next_episode], [12, 13])
    await web.goto(`${server}/item/${frieren.id}`)
    await web.locator('.history li', { hasText: 'Episode 12.5' }).waitFor()
  })

  await step('a show can be watched again, and every viewing stays in the history', async () => {
    const dark = await find('Dark')
    await web.goto(`${server}/item/${dark.id}`)
    await web.getByRole('button', { name: 'Watch again' }).waitFor({ state: 'detached' })
    await web.getByLabel('Status').selectOption('completed')
    await web.getByRole('button', { name: 'Watch again' }).click()
    await web.getByText('You are watching this for the 2nd time').waitFor()
    await web.locator('.stepper').getByText('0 of 5').waitFor()
    await web.getByRole('button', { name: 'One episode forward' }).click()
    await web.getByRole('button', { name: 'One episode forward' }).click()
    await web.locator('.stepper').getByText('2 of 5').waitFor()
    const rows = () => web.locator('.history li').count()
    const had = await rows()
    await web.getByRole('button', { name: 'Add an entry' }).click()
    await web.getByLabel('Season, 0 for specials').fill('0')
    await web.getByLabel('Episode', { exact: true }).fill('1')
    await web.getByLabel('Day').fill('2020-05-04')
    await web.screenshot({ path: join(shots, 'add-viewing.png') })
    await web.getByRole('button', { name: 'Add', exact: true }).last().click()
    await until('the entry', async () => (await rows()) === had + 1)
    await web.getByRole('button', { name: 'Remove Special 1 from the history' }).click()
    await until('the entry to go', async () => (await rows()) === had)
    for (let n = 0; n < 3; n++) {
      await web.locator('.stepper').getByText(`${n + 2} of 5`).waitFor()
      if (n === 2) {
        await web.locator('.history li', { hasText: 'Season 2, episode 1, 2nd time' }).waitFor()
        await web.screenshot({ path: join(shots, 'rewatch.png'), fullPage: true })
      }
      await web.getByRole('button', { name: 'One episode forward' }).click()
    }
    await web.getByText('watched 2 times').waitFor()
    await web.getByRole('button', { name: 'Watch again' }).click()
    await web.getByText('for the 3rd time').waitFor()
    await web.getByRole('button', { name: 'Stop, and mark it as completed again' }).click()
    await web.getByText('for the 3rd time').waitFor({ state: 'detached' })
    const end = await find('Dark')
    assert.deepEqual([end.status, end.rewatches, end.rewatching], ['completed', 1, false])
  })

  await step('two cuts of a film stand next to each other', async () => {
    const usual = await find('The Matrix')
    const page = await context.newPage()
    await page.goto(at('films.test', '/p?t=' + encodeURIComponent("The Matrix (Director's Cut)")))
    const popup = await popupFor(page)
    await popup.locator('#save').waitFor()
    assert.equal(await popup.locator('#version').isVisible(), false)
    await popup.getByLabel('Type').selectOption('movie')
    assert.equal(await popup.locator('#version').inputValue(), "Director's Cut")
    await popup.setViewportSize({ width: 368, height: 520 })
    await popup.screenshot({ path: join(shots, 'extension-version.png') })
    await popup.getByRole('button', { name: 'Save', exact: true }).click()
    await popup.getByText("Added “The Matrix (Director's Cut)”").waitFor()
    await popup.close()
    await page.close()
    const cut = await until('the match', async () => (await items()).find((i) => i.version === "Director's Cut" && i.provider_id === usual.provider_id))
    await web.goto(`${server}/item/${cut.id}`)
    await web.getByRole('link', { name: 'Usual version' }).click()
    await web.getByRole('button', { name: 'Add another version' }).click()
    await web.getByRole('textbox', { name: 'Version' }).fill('Extended')
    await web.getByRole('button', { name: 'Add', exact: true }).last().click()
    await web.getByRole('heading', { name: 'The Matrix Extended' }).waitFor()
    await web.getByRole('link', { name: "Director's Cut" }).waitFor()
    await web.screenshot({ path: join(shots, 'versions.png'), fullPage: true })
    await web.goto(`${server}/library`)
    await web.locator('.poster', { hasText: 'The Matrix (Extended)' }).waitFor()
    assert.equal((await items()).filter((i) => i.title === 'The Matrix').length, 3)
  })

  await step('a browser that changes hands sends each report only to the person it is from', async () => {
    const api = async (method, path, body, cookie = '') => {
      const response = await fetch(`http://127.0.0.1:${port}/api/v1${path}`, { method, headers: { 'Content-Type': 'application/json', cookie }, body: body && JSON.stringify(body) })
      assert.ok(response.ok, `${method} ${path}: ${response.status}`)
      return { data: await response.json(), cookie: response.headers.get('set-cookie')?.split(';')[0] }
    }
    const stored = (key) => worker.evaluate(async (k) => (await chrome.storage.local.get(k))[k], key)
    const wakeUp = () => worker.evaluate(() => chrome.alarms.create('sync', { when: Date.now() + 500, periodInMinutes: 1 }))
    const { cookie: samsCookie } = await api('POST', '/login', { username: 'sam', password: 'correct horse' })
    const { data: sam } = await api('GET', '/status', undefined, samsCookie)
    // An extension that was connected before 1.8 doesn't know its person yet.
    await worker.evaluate(() => chrome.storage.local.remove('person'))
    await wakeUp()
    await until('the person behind the code', async () => (await stored('person')) === sam.person)

    await api('POST', '/people', { username: 'alex', password: 'battery staple' }, samsCookie)
    const { cookie } = await api('POST', '/login', { username: 'alex', password: 'battery staple' })
    const { data: alex } = await api('GET', '/status', undefined, cookie)
    const { data: code } = await api('POST', '/tokens', { name: 'the same browser' }, cookie)
    const report = (person, title) => ({ person, mode: 'save', page: { url: `https://pages.test/${title}`, title } })
    await worker.evaluate((queue) => chrome.storage.local.set({ queue }), [report(sam.person, 'Left by Sam'), report(alex.person, 'Left by Alex')])
    const options = await context.newPage()
    await options.goto(`${extensionUrl}options.html`)
    await options.getByRole('button', { name: 'Use another code' }).click()
    await options.getByLabel('Connection code').fill(`${server}/#keeptrack=${code.token}`)
    await options.getByRole('button', { name: 'Connect' }).click()
    await until('the new person', async () => (await stored('person')) === alex.person)
    await options.close()
    await wakeUp()
    await until('the reports to be sent', async () => (await stored('queue')).length === 0)
    assert.deepEqual((await api('GET', '/items', undefined, cookie)).data.map((i) => i.title), ['Left by Alex'])
    assert.equal((await items()).filter((i) => i.title.startsWith('Left by')).length, 0)
  })

  await step('Settings copies the code of a browser that is already set up', async () => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    // Browsers only offer the clipboard on https and on localhost.
    const page = await context.newPage()
    await page.goto(`http://localhost:${port}/settings`)
    await page.getByLabel('User name').fill('sam')
    await page.getByLabel('Password', { exact: true }).fill('correct horse')
    await page.getByRole('button', { name: 'Sign in' }).click()
    await page.getByLabel('Name for this browser').fill('Laptop')
    await page.getByRole('button', { name: 'Create code' }).click()
    const code = await page.getByLabel('Connection code').inputValue()
    await page.reload()
    await page.getByRole('button', { name: 'Copy code of Laptop' }).click()
    await page.getByText('Copied').waitFor()
    assert.equal(await page.getByLabel('Connection code').inputValue(), code)
    assert.equal(await page.evaluate(() => navigator.clipboard.readText()), code)
    await page.locator('#extension .notice').scrollIntoViewIfNeeded()
    await page.screenshot({ path: join(shots, 'copy-code.png') })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.locator('#extension .links').scrollIntoViewIfNeeded()
    await page.screenshot({ path: join(shots, 'copy-code-phone.png') })
    await page.getByRole('button', { name: 'Disconnect Laptop' }).click()
    await page.getByText('Disconnected').waitFor()
    assert.equal(await page.getByLabel('Connection code').count(), 0)
    await page.close()
  })

  await step('every page renders in both themes and on a phone', async () => {
    const id = (await find('Dark')).id
    for (const [name, path] of [['watch', '/'], ['library', '/library'], ['sites', '/sites'], ['item', `/item/${id}`], ['import', '/import'], ['settings', '/settings'], ['customize-default', '/customize']]) {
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
      const version = web.getByText('KeepTrack dev', { exact: true }) // releases take theirs from the tag
      await version.scrollIntoViewIfNeeded()
      assert.ok(await version.evaluate((e) => document.elementFromPoint(e.getBoundingClientRect().left + 30, e.getBoundingClientRect().top + 5) === e), `the version is covered on ${path}`)
      if (name === 'settings') await web.screenshot({ path: join(shots, 'version-phone.png') })
      await web.screenshot({ path: join(shots, `${name}-phone.png`) })
    }
  })

  await step('a browser that is closed and opened again stays connected, and is not asked for a code', async () => {
    const profile = join(work, 'restart-profile')
    const start = () =>
      chromium.launchPersistentContext(profile, {
        channel: 'chromium',
        args: [`--disable-extensions-except=${extension}`, `--load-extension=${extension}`, '--host-resolver-rules=MAP *.test 127.0.0.1'],
        ...(process.env.E2E_BROWSER ? { executablePath: process.env.E2E_BROWSER, channel: undefined } : {}),
      })
    const call = (method, path, body) =>
      web.evaluate(async ([m, p, b]) => (await fetch(`/api/v1${p}`, { method: m, headers: { 'Content-Type': 'application/json' }, body: b && JSON.stringify(b) })).json(), [method, path, body])
    const code = await call('POST', '/tokens', { name: 'restarted' })
    let browser = await start()
    try {
      const home = new URL('/', (await installed(browser)).url()).href
      const own = await browser.newPage()
      await own.goto(`${home}options.html`)
      await own.getByLabel('Connection code').fill(`${server}/#keeptrack=${code.token}`)
      await own.getByRole('button', { name: 'Connect' }).click()
      await own.getByRole('heading', { name: 'This browser is connected' }).waitFor()
      await browser.close()

      browser = await start()
      browser.setDefaultTimeout(8000)
      const again = await browser.newPage()
      await again.goto(`${home}options.html`)
      await again.getByText(`Connected to ${server}`).waitFor()
      assert.equal(await again.getByLabel('Connection code').isVisible(), false)
      assert.equal(await again.evaluate(() => chrome.storage.local.get('token').then((s) => s.token)), code.token)
      await again.screenshot({ path: join(shots, 'extension-restarted.png') })

      // Only a code that the server really no longer knows asks for a new connection, with the reason.
      const tokens = await call('GET', '/tokens')
      await call('DELETE', `/tokens/${tokens.find((t) => t.name === 'restarted').id}`)
      await again.reload()
      await again.getByText('KeepTrack no longer accepts this browser').waitFor()
      await again.screenshot({ path: join(shots, 'extension-refused.png') })
      assert.equal(await again.getByLabel('Connection code').isVisible(), false)

      // One click there and one on the server's page bring it back, with signing in on the way.
      const connect = async () => {
        const [page] = await Promise.all([browser.waitForEvent('page'), again.getByRole('button', { name: `Connect to ${new URL(server).host}` }).click()])
        return page
      }
      const kept = () => again.evaluate(() => chrome.storage.local.get('token').then((s) => s.token))
      const page = await connect()
      page.on('pageerror', (e) => problems.push(e.message))
      await page.getByLabel('User name').fill('sam')
      await page.getByLabel('Password', { exact: true }).fill('correct horse')
      await page.getByRole('button', { name: 'Sign in' }).click()
      await page.getByRole('heading', { name: 'Connect this browser' }).waitFor()
      await page.getByLabel('Name for this browser').fill('one click')
      await page.screenshot({ path: join(shots, 'connect-browser.png') })
      await page.getByRole('button', { name: 'Allow', exact: true }).click()
      await page.getByRole('heading', { name: 'This browser is connected' }).waitFor()
      await page.screenshot({ path: join(shots, 'connect-browser-done.png') })
      await again.getByText(`Connected to ${server}`).waitFor()
      const token = await kept()
      assert.notEqual(token, code.token)

      // The page has no more say afterwards, not even with a code that works.
      const other = await call('POST', '/tokens', { name: 'somebody else' })
      const answer = await page.evaluate(
        (text) =>
          new Promise((resolve) => {
            addEventListener('message', ({ data }) => data.keeptrack === 'answer' && resolve(data))
            postMessage({ keeptrack: 'code', code: text }, location.origin)
          }),
        `${server}/#keeptrack=${other.token}`,
      )
      assert.equal(answer.ok, false)
      assert.equal(await kept(), token)

      // An extension that lost everything gets the code of its old entry again.
      await again.evaluate(() => chrome.storage.local.clear())
      await again.evaluate((from) => chrome.storage.local.set({ server: from }), server)
      await again.reload()
      const back = await connect()
      await back.getByRole('button', { name: 'This is one click' }).click()
      await back.getByRole('heading', { name: 'This browser is connected' }).waitFor()
      await again.getByText(`Connected to ${server}`).waitFor()
      assert.equal(await kept(), token)
      assert.equal((await call('GET', '/tokens')).filter((t) => t.name === 'one click').length, 1)
    } finally {
      await browser.close()
    }
  })

  await step('the page for connecting does nothing unless the extension opened it', async () => {
    const page = await context.newPage()
    await page.goto(`${server}/connect/browser`)
    await page.getByText('The extension did not open this page').waitFor()
    assert.equal(await page.getByRole('button', { name: 'Allow', exact: true }).count(), 0)
    await page.setViewportSize({ width: 390, height: 844 })
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'wider than the screen')
    await page.close()
  })

  await step('a new version from another folder stays connected', async () => {
    const keep = ['server', 'token', 'person', 'sites']
    const before = await worker.evaluate((keys) => chrome.storage.local.get(keys), keep)
    assert.ok(before.token)
    cpSync(extension, newer, { recursive: true })
    const manifest = JSON.parse(readFileSync(join(newer, 'manifest.json'), 'utf8'))
    writeFileSync(join(newer, 'manifest.json'), JSON.stringify({ ...manifest, version: '999.0' }))
    const browser = await context.browser().newBrowserCDPSession()
    const { id } = await browser.send('Extensions.loadUnpacked', { path: newer })
    assert.equal(id, new URL(extensionUrl).host)
    const options = await context.newPage()
    await options.goto(`${extensionUrl}options.html`)
    assert.equal(await options.evaluate(() => chrome.runtime.getManifest().version), '999.0')
    await options.getByText(`Connected to ${server}`).waitFor()
    assert.deepEqual(await options.evaluate((keys) => chrome.storage.local.get(keys), keep), before)
    await options.close()
    // The copy from before in this open page would look for videos again by now.
    await web.waitForTimeout(2500)
  })

  assert.deepEqual(problems.filter((p) => !/ERR_CONNECTION|Failed to fetch|ERR_INCOMPLETE/.test(p)), [], 'the web app logged errors')
  console.log('All steps passed.')
} catch (error) {
  console.error(error, problems)
  process.exitCode = 1
} finally {
  await context?.close()
  cleanUp()
}
process.exit()
