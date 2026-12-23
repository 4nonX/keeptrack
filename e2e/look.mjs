// Checks every choice on the Customize page, on two devices at once.
//
//   E2E_DATABASE_URL=postgres://… E2E_PORT=18081 npm run test:look
//
// The database is emptied first. With a port and database of its own this can run next to the other tests.
import assert from 'node:assert/strict'
import { mkdirSync, rmSync } from 'node:fs'
import { join } from 'node:path'

import { chromium } from 'playwright'

import { cleanUp, server, setupCode, step, until } from './stage.mjs'

const shots = join(import.meta.dirname, 'shots', 'look')
rmSync(shots, { recursive: true, force: true })
mkdirSync(shots, { recursive: true })

let browser
const problems = []
try {
  browser = await chromium.launch({ channel: 'chromium', args: ['--host-resolver-rules=MAP *.test 127.0.0.1'], ...(process.env.E2E_BROWSER ? { executablePath: process.env.E2E_BROWSER, channel: undefined } : {}) })
  const context = await browser.newContext({ viewport: { width: 1320, height: 860 }, colorScheme: 'dark' })
  context.setDefaultTimeout(8000)
  const web = await context.newPage()
  web.on('pageerror', (e) => problems.push(e.message))
  web.on('console', (m) => m.type() === 'error' && problems.push(m.text()))

  await step('a small library', async () => {
    await web.goto(server)
    await web.getByLabel('Setup code').fill(await setupCode())
    await web.getByLabel('User name').fill('sam')
    await web.getByLabel('Password', { exact: true }).fill('correct horse')
    await web.getByLabel('Repeat password').fill('correct horse')
    await web.getByRole('button', { name: 'Create account' }).click()
    await web.getByRole('heading', { name: 'Your library is empty' }).waitFor()
    await web.evaluate(async () => {
      const save = (url, title, more = {}) =>
        fetch('/api/v1/capture', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ page: { url, title }, mode: 'save', ...more }) })
      await save('https://anime.test/frieren-5', 'Sousou no Frieren Episode 5', { position: 754, duration: 1400 })
      await save('https://shows.test/dark', 'Dark S01E02')
      await save('https://youtu.be/dQw4w9WgXcQ', 'A long talk', { status: 'planned' })
      await save('https://blog.test/a', 'A page to read', { status: 'planned' })
    })
    await until('the covers', () => web.evaluate(() => fetch('/api/v1/items').then((r) => r.json()).then((all) => all.length === 4 && all.filter((i) => i.cover).length >= 3)))
  })

  await step('the look can be customized and reaches other devices', async () => {
    const phone = await context.newPage()
    await phone.goto(server)
    await phone.getByRole('heading', { name: 'Continue watching' }).waitFor()
    const attribute = (page, name) => page.evaluate((n) => document.documentElement.getAttribute(`data-${n}`), name)
    const color = (page, name) => page.evaluate((n) => {
      const probe = document.body.appendChild(document.createElement('i'))
      probe.style.color = `var(--${n})`
      const context = document.createElement('canvas').getContext('2d')
      context.fillStyle = getComputedStyle(probe).color
      context.fillRect(0, 0, 1, 1)
      probe.remove()
      return [...context.getImageData(0, 0, 1, 1).data.slice(0, 3)]
    }, name)
    const contrast = (a, b) => {
      const [x, y] = [a, b].map((c) => c.map((v) => ((v /= 255) <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4))).map(([r, g, bl]) => 0.2126 * r + 0.7152 * g + 0.0722 * bl).sort((m, n) => n - m)
      return (x + 0.05) / (y + 0.05)
    }
    await web.goto(`${server}/settings`)
    await web.getByRole('link', { name: 'Customize' }).click()
    const pick = (group, label) => web.getByRole('group', { name: group, exact: true }).getByLabel(label, { exact: true }).check()
    // Every palette and even extreme accents have to stay readable.
    for (const mode of ['Light', 'Dark']) {
      await pick('Brightness', mode)
      for (const [palette, accent] of [['Slate', ''], ['Black', ''], ['Moss', '#ffff00'], ['Plum', '#000000'], ['Rust', '#ffffff'], ['Sea', '#0000ff']]) {
        await pick('Palette', palette)
        if (accent) await web.getByLabel('Accent color').fill(accent)
        await until('the color', async () => (await attribute(web, 'palette')) === palette.toLowerCase() && ((await attribute(web, 'accent')) === 'own') === Boolean(accent))
        for (const [a, b] of [['text', 'bg'], ['muted', 'bg'], ['accent', 'bg'], ['accent', 'surface'], ['on-accent', 'accent']]) {
          const ratio = contrast(await color(web, a), await color(web, b))
          assert.ok(ratio >= 4.5, `${a} on ${b} has contrast ${ratio.toFixed(1)} in ${palette} ${mode} ${accent}`)
        }
        if (accent) await web.getByRole('button', { name: 'Use the palette’s color' }).click()
      }
    }
    await pick('Palette', 'Plum')
    await pick('Font', 'Serif')
    await pick('Text size', 'Large')
    await pick('Corners', 'Round')
    await pick('Cover size', 'Large')
    await pick('Under each cover', 'Nothing')
    await web.getByLabel('Sort the library by').selectOption('title')
    await web.getByLabel('Recently added', { exact: true }).check()
    for (let i = 0; i < 3; i += 1) await web.getByRole('button', { name: 'Move Recently added up' }).click()
    await web.getByLabel('Waiting for new episodes', { exact: true }).uncheck()
    await web.getByLabel('Your own CSS').fill('.brand { letter-spacing: 3px }')
    await web.getByRole('button', { name: 'Apply CSS' }).click()
    await web.screenshot({ path: join(shots, 'customize.png'), fullPage: true })
    // The other device follows without a reload.
    await until('the look', async () => (await attribute(phone, 'palette')) === 'plum' && (await phone.evaluate(() => getComputedStyle(document.querySelector('.brand')).letterSpacing)) === '3px')
    assert.deepEqual(await phone.locator('.home h2').allTextContents(), ['Recently added', 'Continue watching', 'Saved for later'])
    assert.ok((await phone.evaluate(() => getComputedStyle(document.documentElement).fontSize)) === '18px')
    await phone.screenshot({ path: join(shots, 'custom-watch.png') })
    // One device can go its own way.
    await phone.goto(`${server}/customize?plain`)
    await phone.getByRole('heading', { name: 'Customize' }).waitFor()
    assert.equal(await phone.evaluate(() => getComputedStyle(document.querySelector('.brand')).letterSpacing), 'normal')
    await web.goto(`${server}/library`)
    await web.locator('.poster').first().waitFor()
    const titles = await web.locator('.poster > .visually-hidden').allTextContents()
    assert.deepEqual(titles, [...titles].sort((a, b) => a.localeCompare(b, undefined, { numeric: true })))
    await web.getByRole('button', { name: 'List' }).click()
    await web.locator('.row-item').first().waitFor()
    await web.waitForTimeout(500)
    await web.screenshot({ path: join(shots, 'custom-list.png') })
    await web.setViewportSize({ width: 390, height: 844 })
    for (const path of ['/', '/library', '/customize']) {
      await web.goto(server + path)
      await web.locator('main h1').first().waitFor({ state: 'attached' })
      await web.waitForTimeout(300)
      assert.equal(await web.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0, `${path} scrolls sideways on a phone with large text`)
      await web.screenshot({ path: join(shots, `custom-phone${path.replace('/', '-')}.png`) })
    }
    await web.setViewportSize({ width: 1320, height: 860 })
    await web.getByLabel('Keep a separate look on this device').check()
    await pick('Palette', 'Moss')
    await web.reload()
    await until('the own look', async () => (await attribute(web, 'palette')) === 'moss')
    assert.equal(await web.evaluate(() => fetch('/api/v1/look').then((r) => r.json()).then((l) => l.palette)), 'plum')
    await web.getByLabel('Keep a separate look on this device').uncheck()
    await until('the shared look', async () => (await attribute(web, 'palette')) === 'plum')
    await web.getByLabel('Your own CSS').fill('')
    await web.getByRole('button', { name: 'Apply CSS' }).click()
    await web.getByRole('button', { name: 'Reset everything' }).click()
    await until('the reset', async () => (await web.evaluate(() => fetch('/api/v1/look').then((r) => r.json()))).palette === 'sea')
    await phone.close()
  })

  assert.deepEqual(problems, [], 'the web app logged errors')
  console.log('All steps passed.')
} catch (error) {
  console.error(error, problems)
  process.exitCode = 1
} finally {
  await browser?.close()
  cleanUp()
}
process.exit()
