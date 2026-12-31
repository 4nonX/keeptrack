// Checks every choice on the Customize page, the Watch page and the person's own pages, on two devices at once.
//
//   E2E_DATABASE_URL=postgres://… E2E_PORT=18081 npm run test:look
//
// The database is emptied first. With a port and database of its own this can run next to the other tests.
import assert from 'node:assert/strict'
import { mkdirSync, rmSync } from 'node:fs'
import { join } from 'node:path'

import { chromium } from 'playwright'

import { at, cleanUp, server, setupCode, step, until } from './stage.mjs'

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

  await step('the Watch page is divided by type and can be filtered', async () => {
    await web.evaluate(async () => {
      const save = (path, title, kind, status) =>
        fetch('/api/v1/capture', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ page: { url: `https://${kind}.test/${path}`, title }, title, kind, status, mode: 'save' }) })
      for (let i = 1; i <= 8; i += 1) await save(`v${i}`, `Talk number ${i}`, 'video', 'planned')
      await save('soup', 'Onion soup', 'link', 'planned')
      await save('dune', 'Dune', 'book', 'watching')
    })
    await web.goto(server)
    const section = (name) => web.locator('.home section', { has: web.getByRole('heading', { name, exact: true, level: 2 }) })
    const groups = async (name) => (await section(name).locator('h3').allTextContents()).map((t) => t.trim())
    await until('the groups', async () => (await groups('Saved for later')).join() === 'Videos 9,Bookmarks 2')
    assert.deepEqual(await groups('Continue watching and reading'), ['Anime 1', 'TV shows 1', 'Books 1'])
    assert.equal(await section('Saved for later').locator('.poster').count(), 8, 'six videos and both bookmarks')
    await web.screenshot({ path: join(shots, 'watch-by-type.png'), fullPage: true })
    // One type at a time shows all of it.
    await web.getByRole('button', { name: /^Videos/ }).click()
    await until('only videos', async () => (await web.locator('.home h2').allTextContents()).join() === 'Saved for later')
    assert.equal(await web.locator('.poster').count(), 9)
    await web.getByLabel('Sort by').selectOption('title')
    assert.equal(await web.locator('.poster-title').first().textContent(), 'A long talk')
    await web.getByLabel('Filter', { exact: true }).fill('number 7')
    await until('the search', async () => (await web.locator('.poster').count()) === 1)
    await web.locator('.poster').click()
    await web.getByRole('heading', { name: 'Talk number 7' }).waitFor()
    await web.goBack()
    await until('the same search', async () => (await web.locator('.poster').count()) === 1)
    // Even the fastest typing loses nothing.
    await web.getByLabel('Filter', { exact: true }).fill('')
    await web.getByLabel('Filter', { exact: true }).pressSequentially('nothing like this')
    assert.equal(await web.getByLabel('Filter', { exact: true }).inputValue(), 'nothing like this')
    await web.getByText('Nothing on this page matches these filters.').waitFor()
    await web.getByRole('navigation').getByRole('link', { name: 'Watch' }).click()
    await until('the empty search field', async () => (await web.getByLabel('Filter', { exact: true }).inputValue()) === '')
    await web.getByRole('link', { name: 'All 9 Videos' }).click()
    await until('the videos in the library', async () => (await web.locator('.poster').count()) === 9)
  })

  await step('the groups can be edited, and are the same on Watch and in the library', async () => {
    const phone = await context.newPage()
    phone.on('pageerror', (e) => problems.push(e.message))
    await phone.setViewportSize({ width: 390, height: 844 })
    await phone.goto(`${server}/library`)
    const tabs = async (page) => (await page.getByRole('group', { name: 'Group', exact: true }).getByRole('button').allTextContents()).map((t) => t.trim()).join()
    const under = async (name) =>
      (await web.locator('.home section', { has: web.getByRole('heading', { name, exact: true, level: 2 }) }).locator('h3').allTextContents()).map((t) => t.trim()).join()
    await until('the usual groups', async () => (await tabs(phone)) === 'All 14,Anime 1,TV shows 1,Books 1,Videos 9,Bookmarks 2')
    // Every control of a page has the same height, and the pencil after the tabs stays in view on a phone.
    for (const page of [phone, web]) {
      await page.goto(`${server}/library`)
      await page.locator('.filters').waitFor()
      const heights = await page.evaluate(() => [...document.querySelectorAll('.tabs .button, .filters > input, .filters select, .segments')].map((e) => e.getBoundingClientRect().height))
      assert.equal(new Set(heights).size, 1, `controls of different heights: ${heights}`)
      const pencil = await page.getByRole('link', { name: 'Edit groups' }).boundingBox()
      assert.ok(pencil.x >= 0 && pencil.x + pencil.width <= page.viewportSize().width, 'the pencil is out of view')
    }
    await web.goto(server)
    await web.getByRole('link', { name: 'Edit groups' }).click()
    await web.getByRole('heading', { name: 'Groups', exact: true }).waitFor()
    const dialog = web.getByRole('dialog')

    // Two types in one group, with a new name.
    await web.getByRole('button', { name: 'Edit TV shows' }).click()
    await dialog.getByLabel('Name', { exact: true }).fill('Shows')
    await dialog.getByLabel('Anime').check()
    await dialog.getByText('moves here from “Anime”').waitFor()
    await web.screenshot({ path: join(shots, 'group-edit.png') })
    await dialog.getByRole('button', { name: 'Save' }).click()
    await dialog.waitFor({ state: 'detached' })
    // A group for a tag.
    await web.evaluate(async () => {
      const all = await fetch('/api/v1/items').then((r) => r.json())
      for (const title of ['Talk number 1', 'Onion soup'])
        await fetch(`/api/v1/items/${all.find((i) => i.title === title).id}`, { method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ tags: ['kitchen'] }) })
    })
    await web.getByRole('button', { name: 'Add group' }).click()
    await dialog.getByLabel('Name', { exact: true }).fill('Cooking')
    assert.ok(await dialog.getByRole('button', { name: 'Save' }).isDisabled(), 'a group with nothing in it')
    await dialog.getByLabel('Everything with this tag').fill('Kitchen')
    await dialog.getByRole('button', { name: 'Save' }).click()
    for (let i = 0; i < 4; i += 1) await web.getByRole('button', { name: 'Move Cooking up' }).click()
    await web.getByRole('button', { name: 'Remove Bookmarks' }).click()
    await web.getByText('In no group: Bookmarks.').waitFor()
    await web.locator('#groups').screenshot({ path: join(shots, 'groups-settings.png') })

    const now = 'All 14,Shows 2,Cooking 2,Books 1,Videos 8,Other 1'
    await until('the groups on the phone', async () => (await tabs(phone)) === now)
    await phone.getByRole('button', { name: /^Cooking/ }).click()
    await until('what is tagged', async () => (await phone.locator('.poster').count()) === 2)
    await phone.goto(`${server}/library?kind=link`)
    await until('everything, because that group is gone', async () => (await phone.locator('.poster').count()) === 14)
    for (const path of ['/', '/library', '/customize']) {
      await phone.goto(server + path)
      await phone.locator('main h1').first().waitFor({ state: 'attached' })
      await phone.waitForTimeout(300)
      assert.equal(await phone.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0, `${path} scrolls sideways on a phone`)
      await phone.screenshot({ path: join(shots, `groups-phone${path.replace('/', '-')}.png`) })
    }
    await web.getByLabel('Recently added', { exact: true }).check()
    await web.getByRole('navigation').getByRole('link', { name: 'Watch' }).click()
    await until('the groups on Watch', async () => (await tabs(web)) === now)
    assert.equal(await under('Continue watching and reading'), 'Shows 2,Books 1')
    assert.equal(await under('Saved for later'), 'Cooking 2,Videos 8,Other 1')
    assert.equal(await under('Recently added'), 'Shows 2,Cooking 2,Books 1,Videos 8,Other 1')
    await web.screenshot({ path: join(shots, 'watch-groups.png'), fullPage: true })
    await web.getByRole('link', { name: 'Edit groups' }).click()
    await web.getByRole('button', { name: 'Back to one group for each type' }).click()
    await web.getByLabel('Recently added', { exact: true }).uncheck()
    await web.evaluate(async () => {
      const all = await fetch('/api/v1/items').then((r) => r.json())
      for (const { id } of all.filter((i) => i.tags.includes('kitchen')))
        await fetch(`/api/v1/items/${id}`, { method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ tags: [] }) })
    })
    await phone.goto(`${server}/library`)
    await until('the usual tabs', async () => (await tabs(phone)) === 'All 14,Anime 1,TV shows 1,Books 1,Videos 9,Bookmarks 2')
    await phone.close()
  })

  await step('own pages can be made, named, filled and put in order', async () => {
    const phone = await context.newPage()
    phone.on('pageerror', (e) => problems.push(e.message))
    await phone.setViewportSize({ width: 390, height: 844 })
    await phone.goto(server)
    const menu = async (page) => (await page.locator('.nav a:not(.brand)').allTextContents()).map((t) => t.trim()).join(' ')
    await web.getByRole('link', { name: 'Settings' }).click()
    const add = async (name) => {
      await web.getByLabel('Name of the new page').fill(name)
      await web.getByRole('button', { name: 'Add page' }).click()
    }
    await add('Cooking')
    await until('the page in the menu', async () => (await menu(web)) === 'Watch Library Cooking Sites Import Settings Add')
    await add('cooking')
    await web.getByText('You already have a page with that name.').waitFor()
    // The browser itself logs the refusal.
    await until('the logged refusal', () => problems.some((p) => p.includes('status of 400')))
    problems.splice(problems.findIndex((p) => p.includes('status of 400')), 1)
    await add('Read at work')
    // Quick clicks all count.
    for (let i = 0; i < 2; i += 1) await web.getByRole('button', { name: 'Move Cooking up' }).click()
    await web.getByRole('button', { name: 'Move Import down' }).click()
    const order = 'Cooking Watch Library Read at work Sites Settings Import Add'
    await until('the new order', async () => (await menu(web)) === order)
    await until('the new order on the phone', async () => (await menu(phone)) === order)
    await web.locator('#pages').screenshot({ path: join(shots, 'pages-settings.png') })

    // Something new, and something that was there before.
    await web.getByRole('link', { name: 'Cooking' }).click()
    await web.getByText('Nothing is on this page yet.').waitFor()
    await web.getByRole('link', { name: 'Add to this page' }).click()
    await web.getByRole('heading', { name: 'Add to Cooking' }).waitFor()
    await web.getByLabel('Title or web address').fill(at('127.0.0.1', '/bread?t=Rye%20bread'))
    await web.getByRole('button', { name: 'Save link' }).click()
    await web.getByRole('heading', { name: 'Cooking', level: 1 }).waitFor()
    await web.locator('.poster', { hasText: 'Rye bread' }).waitFor()
    await web.getByRole('link', { name: 'Library' }).click()
    await web.locator('.poster', { hasText: 'Onion soup' }).click()
    const tags = () => web.evaluate(() => fetch('/api/v1/items').then((r) => r.json()).then((all) => all.find((i) => i.title === 'Onion soup').tags.join()))
    await web.getByLabel('Read at work').click()
    await web.getByLabel('Cooking').click()
    await until('both pages', async () => (await tags()) === 'Read at work,Cooking')
    await web.getByLabel('Read at work').click()
    await until('one page', async () => (await tags()) === 'Cooking')

    // A new name keeps what is on the page.
    await web.getByRole('link', { name: 'Settings' }).click()
    await web.getByRole('button', { name: 'Rename Cooking' }).click()
    await web.getByLabel('Name', { exact: true }).fill('Recipes')
    await web.getByRole('button', { name: 'Save', exact: true }).click()
    await web.getByRole('link', { name: 'Recipes' }).click()
    await until('both recipes', async () => (await web.locator('.poster').count()) === 2)
    await web.getByLabel('Filter', { exact: true }).fill('soup')
    await until('one recipe', async () => (await web.locator('.poster').count()) === 1)
    await web.getByLabel('Filter', { exact: true }).fill('')
    await until('both again', async () => (await web.locator('.poster').count()) === 2)
    await web.screenshot({ path: join(shots, 'own-page.png') })

    await phone.getByRole('link', { name: 'Recipes' }).click()
    await phone.locator('.poster').first().waitFor()
    await phone.screenshot({ path: join(shots, 'own-page-phone.png') })
    for (const path of ['/', '/settings']) {
      await phone.goto(server + path)
      await phone.locator('main h1').first().waitFor({ state: 'attached' })
      assert.equal(await phone.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0, `${path} scrolls sideways on a phone`)
      await phone.waitForTimeout(300)
      await phone.screenshot({ path: join(shots, `pages-phone${path.replace('/', '-')}.png`) })
    }
    // With more pages than fit, the last one and Add can still be reached.
    await phone.getByRole('navigation').getByRole('link', { name: 'Import' }).click()
    await phone.getByRole('heading', { name: 'Import', level: 1 }).waitFor()
    assert.ok(await phone.locator('.nav-add').evaluate((e) => e.getBoundingClientRect().right <= innerWidth && e.contains(document.elementFromPoint(e.getBoundingClientRect().x + 20, e.getBoundingClientRect().y + 20))), 'Add is out of reach')
    await phone.close()

    await web.getByRole('link', { name: 'Settings' }).click()
    await web.getByRole('button', { name: 'Delete Recipes' }).click()
    await web.getByRole('button', { name: 'Delete page' }).click()
    await until('the menu without it', async () => (await menu(web)) === 'Watch Library Read at work Sites Settings Import Add')
    assert.equal(await web.evaluate(() => fetch('/api/v1/items').then((r) => r.json()).then((all) => all.filter((i) => i.tags.includes('Recipes')).length)), 2)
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
