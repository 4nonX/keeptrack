// Opens every page in every language that KeepTrack has words for, and in one that it doesn't have.
//
//   E2E_DATABASE_URL=postgres://… E2E_PORT=18084 npm run test:languages
//
// The database is emptied first. With a port and database of its own this can run next to the other tests.
import assert from 'node:assert/strict'
import { mkdirSync, readFileSync, rmSync } from 'node:fs'
import { join } from 'node:path'

import { chromium } from 'playwright'

import { available, isRightToLeft, pickLanguage } from '../extension/translate.js'
import { cleanUp, installed, root, server, setupCode, step, testExtension, until, work } from './stage.mjs'

const shots = join(import.meta.dirname, 'shots', 'languages')
rmSync(shots, { recursive: true, force: true })
mkdirSync(shots, { recursive: true })

const wordsOf = (list) => JSON.parse(readFileSync(join(root, `extension/languages/${list}.json`), 'utf8'))
const executable = process.env.E2E_BROWSER ? { executablePath: process.env.E2E_BROWSER, channel: undefined } : {}
const hosts = '--host-resolver-rules=MAP *.test 127.0.0.1'

/** Every text and label on a page that is still the English one. */
async function leftInEnglish(page, words) {
  const shown = await page.evaluate(() => {
    const found = [document.title.replace(' · KeepTrack', '')]
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT)
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      if (node.nodeType === Node.TEXT_NODE) found.push(node.data.trim())
      else for (const name of ['aria-label', 'placeholder', 'title']) found.push(node.getAttribute(name) ?? '')
    }
    return found
  })
  const translated = new Set(Object.values(words).flatMap((word) => (typeof word === 'string' ? [word] : Object.values(word))))
  // “Dark” is also a show in the library.
  return shown.filter((text) => Object.hasOwn(words, text) && !translated.has(text) && text !== 'Dark')
}

let browser
const problems = []
const watch = (page, name) => {
  page.on('pageerror', (e) => problems.push(`${name}: ${e.message}`))
  return page
}
try {
  await step('the language is picked from those that the browser asks for', () => {
    const list = (...wanted) => pickLanguage(wanted, ['ar', 'de', 'en', 'nb', 'pt-BR', 'pt-PT', 'sr', 'zh-Hans', 'zh-Hant']).list
    assert.equal(list('de-AT', 'en'), 'de')
    assert.equal(list('gsw', 'de-CH'), 'de')
    assert.equal(list('haw', 'en-US', 'de'), 'en')
    assert.equal(list('no'), 'nb')
    assert.equal(list('nn-NO'), 'nb')
    assert.deepEqual([list('pt'), list('pt-BR'), list('pt-PT'), list('pt-AO')], ['pt-BR', 'pt-BR', 'pt-PT', 'pt-PT'])
    assert.deepEqual([list('zh'), list('zh-CN'), list('zh-TW'), list('zh-HK'), list('zh-Hant-MO')], ['zh-Hans', 'zh-Hans', 'zh-Hant', 'zh-Hant', 'zh-Hant'])
    assert.deepEqual([list('sr'), list('sr-Latn')], ['sr', ''])
    assert.equal(list('haw', '*', ''), '')
  })

  browser = await chromium.launch({ channel: 'chromium', args: [hosts], ...executable })
  let signedIn
  let item
  await step('a German browser gets a German KeepTrack', async () => {
    const context = await browser.newContext({ locale: 'de-DE', colorScheme: 'dark', viewport: { width: 1320, height: 900 } })
    context.setDefaultTimeout(8000)
    const web = watch(await context.newPage(), 'de')
    await web.goto(server)
    await web.getByLabel('Einrichtungscode').fill('nonsense')
    await web.getByLabel('Benutzername').fill('sam')
    await web.getByLabel('Passwort', { exact: true }).fill('correct horse')
    await web.getByLabel('Passwort wiederholen').fill('correct horse')
    await web.getByRole('button', { name: 'Konto erstellen' }).click()
    // The server writes its messages in English.
    await web.getByText('Dieser Einrichtungscode ist falsch.').waitFor()
    await web.getByLabel('Einrichtungscode').fill(await setupCode())
    await web.getByRole('button', { name: 'Konto erstellen' }).click()
    await web.getByRole('heading', { name: 'Deine Bibliothek ist leer' }).waitFor()
    await web.evaluate(async () => {
      const save = (url, title, more = {}) =>
        fetch('/api/v1/capture', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ page: { url, title }, mode: 'save', ...more }) })
      await save('https://anime.test/frieren-5', 'Sousou no Frieren Episode 5', { position: 754, duration: 1400 })
      await save('https://shows.test/dark', 'Dark S01E02')
      await save('https://blog.test/a', 'A page to read')
    })
    const items = () => web.evaluate(() => fetch('/api/v1/items').then((r) => r.json()))
    item = await until('the covers', async () => {
      const all = await items()
      return all.length === 3 && all.find((i) => i.title.includes('Frieren') && i.cover)
    })
    await web.reload()
    await web.getByRole('heading', { name: 'Weiterschauen' }).waitFor()
    await web.getByRole('heading', { name: 'Serien 1' }).waitFor()
    await web.goto(`${server}/item/${item.id}`)
    await web.getByText(/^Folge 5, .*Minute/).waitFor()
    await web.screenshot({ path: join(shots, 'item-de.png') })

    // The usual groups follow the language, and one with a name of its own keeps it.
    await web.goto(`${server}/customize`)
    await web.getByRole('button', { name: 'Serien bearbeiten' }).click()
    await web.getByRole('dialog').getByRole('button', { name: 'Speichern' }).click()
    await web.getByRole('button', { name: 'Filme bearbeiten' }).click()
    await web.getByRole('dialog').getByLabel('Name').fill('Kino')
    await web.getByRole('dialog').getByRole('button', { name: 'Speichern' }).click()
    const stored = await until('the groups', async () => {
      const { groups } = await web.evaluate(() => fetch('/api/v1/look').then((r) => r.json()))
      return groups.some((g) => g.name === 'Kino') && groups
    })
    assert.deepEqual(stored.map((g) => g.name), ['Anime', 'TV shows', 'Kino', 'Books', 'Videos', 'Bookmarks'])
    signedIn = await context.storageState()
    await context.close()
  })

  const pages = ['/', '/library', '/sites', '/add', '/import', '/connections', '/customize', '/settings', `/item/${item.id}`]
  /** Looks at all pages in one language, also on a phone, where long words cause the most trouble. */
  async function visit(list) {
    const words = wordsOf(list)
    const context = await browser.newContext({ locale: list, storageState: signedIn, colorScheme: 'light', viewport: { width: 760, height: 780 } })
    context.setDefaultTimeout(8000)
    const web = watch(await context.newPage(), list)
    for (const path of pages) {
      await web.goto(server + path)
      await web.locator('main h1, main h2').first().waitFor({ state: 'attached' })
      await web.waitForTimeout(250) // the parts that load by themselves, such as the browsers in the settings
      assert.deepEqual(await web.evaluate(() => [document.documentElement.lang, document.documentElement.dir]), [list, isRightToLeft(list) ? 'rtl' : 'ltr'])
      if (list !== 'en') assert.deepEqual(await leftInEnglish(web, words), [], `${list}: English on ${path}`)
      for (const [device, width] of [['a small window', 760], ['a phone', 360]]) {
        await web.setViewportSize({ width, height: 780 })
        const wide = await web.evaluate(() => {
          const over = document.documentElement.scrollWidth - document.documentElement.clientWidth
          const outside = [...document.querySelectorAll('main *')].filter((e) => e.getBoundingClientRect().right > document.documentElement.clientWidth || e.getBoundingClientRect().left < 0)
          return over > 0 && [over, ...outside.slice(-3).map((e) => `${e.tagName} ${e.className}: ${e.textContent.slice(0, 60)}`)]
        })
        if (wide) problems.push(`${list}: ${path} scrolls sideways on ${device}, ${JSON.stringify(wide)}`)
        const squeezed = await web.evaluate(() =>
          [...document.querySelectorAll('main *')]
            .filter((e) => {
              const box = e.getBoundingClientRect()
              const own = [...e.childNodes].some((n) => n.nodeType === Node.TEXT_NODE && n.data.trim().length > 3)
              return own && !e.closest('select, .sr-only') && box.width > 1 && box.width < 40 && box.height > 90
            })
            .map((e) => `${e.tagName} ${e.className}: ${e.textContent.slice(0, 60)}`),
        )
        if (squeezed.length) problems.push(`${list}: ${path} squeezes text on ${device}, ${JSON.stringify(squeezed)}`)
      }
      const name = path === '/' ? 'watch' : path.split('/')[1]
      if (['watch', 'item', 'customize'].includes(name)) await web.screenshot({ path: join(shots, `${name}-${list}.png`), fullPage: true })
    }
    await context.close()
  }
  await step(`every page is translated and fits its window in ${available.length} languages`, async () => {
    const waiting = [...available]
    const visitor = async () => {
      for (let list = waiting.shift(); list; list = waiting.shift()) await visit(list)
    }
    await Promise.all([visitor(), visitor(), visitor(), visitor()])
  })

  await step('in any other language the browser can translate the page', async () => {
    const context = await browser.newContext({ locale: 'haw', storageState: signedIn, viewport: { width: 1320, height: 900 } })
    context.setDefaultTimeout(8000)
    const web = watch(await context.newPage(), 'haw')
    // Like the translation in Chromium: each text gives way to an element with the translation, also when the page changes.
    await web.addInitScript(() => {
      const translate = (text) => {
        if (!/[a-z]/i.test(text.data) || !text.parentElement || text.parentElement.closest('font, style, script, textarea, option')) return
        const outer = document.createElement('font')
        const inner = outer.appendChild(document.createElement('font'))
        inner.textContent = `‹${text.data}›`
        text.parentNode.insertBefore(outer, text)
        text.remove()
      }
      const all = () => {
        const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT)
        const texts = []
        while (walker.nextNode()) texts.push(walker.currentNode)
        texts.forEach(translate)
      }
      addEventListener('DOMContentLoaded', () => setInterval(all, 50))
    })
    await web.goto(server)
    assert.equal(await web.evaluate(() => document.documentElement.lang), 'en')
    await web.getByText('‹Continue watching›').waitFor()
    for (const name of ['Library', 'Sites', 'Import', 'Settings', 'Watch']) {
      await web.getByRole('link', { name: `‹${name}›`, exact: true }).click()
      await web.getByRole('heading', { name: `‹${name}›`, exact: true }).first().waitFor({ state: 'attached' })
    }
    // Texts that change in place.
    await web.goto(`${server}/item/${item.id}`)
    await web.getByText('‹4 of 28›').waitFor()
    await web.getByRole('button', { name: 'One episode forward' }).click()
    await web.getByText('‹5 of 28›').waitFor()
    assert.equal(await web.getByText('4 of 28').count(), 0)
    await web.goto(`${server}/customize`)
    await web.getByText('‹Right now all your devices share one look.›').waitFor()
    await web.getByRole('checkbox', { name: /Keep a separate look/ }).click()
    await web.getByText('‹Turning this off brings back the shared look.›').waitFor()
    assert.equal(await web.getByText('Right now all your devices share one look.').count(), 0)
    await context.close()
  })

  await step('the extension speaks the language of the browser, too', async () => {
    for (const list of ['de', 'ar'].filter((l) => available.includes(l))) {
      const extension = testExtension()
      const context = await chromium.launchPersistentContext(join(work, `profile-${list}`), {
        channel: 'chromium',
        locale: list,
        viewport: { width: 700, height: 900 },
        args: [`--disable-extensions-except=${extension}`, `--load-extension=${extension}`, `--accept-lang=${list}`, hosts],
        ...executable,
      })
      context.setDefaultTimeout(8000)
      const home = new URL('/', (await installed(context)).url()).href
      const words = wordsOf(list)
      const target = encodeURIComponent('https://shows.test/dark#keeptrack-t=754')
      for (const page of ['options.html', 'popup.html', 'tabs.html', `resume.html#${target}`]) {
        const tab = watch(await context.newPage(), `${list}: ${page}`)
        await tab.goto(home + page)
        await until('the language', () => tab.evaluate(() => document.documentElement.lang === 'en').then((english) => !english))
        assert.deepEqual(await leftInEnglish(tab, words), [], `${list}: English in ${page}`)
        await tab.screenshot({ path: join(shots, `extension-${page.split('.')[0]}-${list}.png`) })
        await tab.close()
      }
      const worker = context.serviceWorkers()[0]
      assert.equal(await worker.evaluate(() => navigator.language.split('-')[0]), list)
      await context.close()
    }
  })

  assert.deepEqual(problems, [])
  console.log('All steps passed.')
} catch (error) {
  console.error(error, problems)
  process.exitCode = 1
} finally {
  await browser?.close()
  cleanUp()
}
process.exit()
