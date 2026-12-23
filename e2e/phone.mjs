// Goes through the extension on a phone-sized touch screen.
//
//   E2E_DATABASE_URL=postgres://… npm run test:phone
//
// This is desktop Chromium that behaves like a phone, not a browser on Android. The database is emptied first.
import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'
import { join } from 'node:path'

import { chromium } from 'playwright'

import { at, cleanUp, server, setupCode, step, testExtension, until, work } from './stage.mjs'

const shots = join(import.meta.dirname, 'shots')
mkdirSync(shots, { recursive: true })

// A mouse on the computer that runs this would make the pages use their desktop sizes: coarse pointer, no hover.
const touchOnly = '--blink-settings=primaryPointerType=2,availablePointerTypes=2,primaryHoverType=1,availableHoverTypes=1'

let context
const problems = []
try {
  const extension = testExtension()
  context = await chromium.launchPersistentContext(join(work, 'phone'), {
    channel: 'chromium',
    viewport: { width: 412, height: 860 },
    deviceScaleFactor: 2,
    isMobile: true,
    hasTouch: true,
    colorScheme: 'dark',
    args: [`--disable-extensions-except=${extension}`, `--load-extension=${extension}`, '--host-resolver-rules=MAP *.test 127.0.0.1', '--autoplay-policy=no-user-gesture-required', touchOnly],
    ...(process.env.E2E_BROWSER ? { executablePath: process.env.E2E_BROWSER, channel: undefined } : {}),
  })
  context.setDefaultTimeout(8000)
  const worker = context.serviceWorkers()[0] ?? (await context.waitForEvent('serviceworker'))
  worker.on('console', (m) => problems.push(`extension: ${m.text()}`))
  const extensionUrl = new URL('/', worker.url()).href
  const web = await context.newPage()
  web.on('pageerror', (e) => problems.push(e.message))
  const frieren = async () => (await web.evaluate(() => fetch('/api/v1/items').then((r) => r.json()))).find((i) => i.title.startsWith('Frieren'))
  const popupFor = async (page) => {
    const id = await worker.evaluate(async (url) => (await chrome.tabs.query({})).find((t) => t.url === url)?.id, page.url())
    const popup = await context.newPage()
    popup.on('pageerror', (e) => problems.push(`popup: ${e.message}`))
    await popup.goto(`${extensionUrl}popup.html?tab=${id}`)
    return popup
  }
  const fits = async (page, name) => {
    assert.ok(await page.evaluate(() => matchMedia('(pointer: coarse)').matches), `${name} does not see a touch screen`)
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0, `${name} scrolls sideways`)
    const small = await page.evaluate(() => [...document.querySelectorAll('button:not(.link), select, input:not([type=checkbox])')].filter((e) => e.checkVisibility() && e.offsetHeight < 44).map((e) => e.id || e.textContent))
    assert.deepEqual(small, [], `${name} has small buttons`)
  }

  await step('a page can only offer a code for its own server', async () => {
    const page = await context.newPage()
    await page.goto(at('www.animesite.test', '/other'))
    await page.evaluate((code) => {
      const input = document.createElement('input')
      input.dataset.keeptrackCode = ''
      input.value = code
      document.body.append(input)
    }, `${server}/#keeptrack=made-up`)
    const popup = await popupFor(page)
    await popup.getByRole('button', { name: 'Connect to KeepTrack', exact: true }).waitFor()
    await popup.close()
    await page.close()
  })

  await step('the popup connects with the code on the open settings page', async () => {
    await web.goto(server)
    await web.getByLabel('Setup code').fill(await setupCode())
    await web.getByLabel('User name').fill('sam')
    await web.getByLabel('Password', { exact: true }).fill('correct horse')
    await web.getByLabel('Repeat password').fill('correct horse')
    await web.getByRole('button', { name: 'Create account' }).tap()
    await web.getByRole('heading', { name: 'Your library is empty' }).waitFor()
    await web.goto(`${server}/settings`)
    await web.getByRole('button', { name: 'Create code' }).tap()
    await web.getByLabel('Connection code').waitFor()
    const popup = await popupFor(web)
    await popup.getByRole('button', { name: `Connect to ${new URL(server).host}` }).tap()
    await popup.getByText('This browser is connected.').waitFor()
    await popup.close()
    const { token } = await worker.evaluate(() => chrome.storage.local.get('token'))
    assert.ok(token)
  })

  let show
  await step('the popup follows a site by touch', async () => {
    show = await context.newPage()
    await show.goto(at('www.animesite.test', '/watch/frieren?n=5'))
    const popup = await popupFor(show)
    await popup.locator('#save').waitFor()
    await popup.getByLabel('Follow my progress on animesite.test').tap()
    await popup.locator('#add-field').waitFor()
    await fits(popup, 'the popup')
    await popup.screenshot({ path: join(shots, 'phone-popup.png') })
    await popup.goto(`${extensionUrl}options.html`)
    await popup.getByText('animesite.test').waitFor()
    await fits(popup, 'the options page')
    await popup.goto(`${extensionUrl}tabs.html`)
    await popup.getByRole('button', { name: 'Read my open tabs' }).tap()
    await popup.locator('#tabs li').first().waitFor()
    await fits(popup, 'the list of open tabs')
    await popup.screenshot({ path: join(shots, 'phone-tabs.png') })
    await popup.close()
  })

  const player = (page) => until('the player', () => page.frames().find((f) => f.url().includes('/player')))
  const timeOf = async (page) => (await player(page)).evaluate(() => Math.floor(document.querySelector('video').currentTime))
  let stopped
  await step('a video saves the exact second when it is paused', async () => {
    await show.bringToFront()
    const frame = await player(show)
    await frame.evaluate(async () => {
      const v = document.querySelector('video')
      if (v.readyState < 1) await new Promise((r) => v.addEventListener('loadedmetadata', r, { once: true }))
      v.currentTime = 400
      v.playbackRate = 16
      await v.play()
    })
    await show.waitForTimeout(5000)
    await frame.evaluate(() => document.querySelector('video').pause())
    stopped = await timeOf(show)
    await until(`second ${stopped}`, async () => (await frieren())?.position_seconds === stopped)
    await show.close()
  })

  await step('the resume link in the library continues there', async () => {
    await web.goto(server)
    const link = web.getByRole('link', { name: /^Resume/ }).first()
    const opened = context.waitForEvent('page')
    await link.tap()
    const page = await opened
    await until('the jump', async () => Math.abs((await timeOf(page)) - stopped) <= 3)
    await page.close()
  })

  await step('a site can be taught by touch, and stopped without a keyboard', async () => {
    const odd = await context.newPage()
    await odd.goto(at('odd.test', '/odd'))
    const pick = async (field) => {
      const popup = await popupFor(odd)
      await popup.locator('#site').waitFor()
      const closed = popup.waitForEvent('close')
      await popup.locator(`[data-pick=${field}]`).evaluate((b) => b.click())
      await closed
      await odd.locator('keeptrack-picker').waitFor({ state: 'attached' })
    }
    await pick('title')
    await odd.screenshot({ path: join(shots, 'phone-picker.png') })
    // The note is closed off from the page, but its button is the one spot where a tap lands on it.
    const spot = await odd.evaluate(() => {
      for (let y = innerHeight - 4; y > 0; y -= 6) for (let x = 4; x < innerWidth; x += 6) if (document.elementFromPoint(x, y)?.localName === 'keeptrack-picker') return { x: x + 6, y: y - 6 }
      return null
    })
    assert.ok(spot, 'the note has no button')
    await odd.touchscreen.tap(spot.x, spot.y)
    await until('the note to close', async () => (await odd.locator('keeptrack-picker').count()) === 0)
    await pick('episode')
    await odd.locator('li.on').tap()
    await until('the lesson', () => web.evaluate(() => fetch('/api/v1/site-rules').then((r) => r.json()).then((rules) => rules.some((r) => r.site === 'odd.test' && r.episode_selector))))
    await odd.close()
  })

  assert.deepEqual(problems, [], 'the extension logged errors')
  console.log('All steps passed.')
} catch (error) {
  console.error(error, problems)
  process.exitCode = 1
} finally {
  await context?.close()
  cleanUp()
}
process.exit()
