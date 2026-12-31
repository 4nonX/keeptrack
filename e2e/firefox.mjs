// Runs the unchanged extension in Firefox, or a browser built from it.
//
//   E2E_DATABASE_URL=postgres://… E2E_FIREFOX=/path/to/firefox npm run test:firefox
//
// The browser must accept unsigned extensions, as Developer Edition does. geckodriver has to be on the PATH.
//
//   E2E_DATABASE_URL=postgres://… E2E_LADYBIRD=/folder/it/is/installed/in npm run test:firefox
//
// Ladybird has no way to answer its permission prompts from here, so it gets a copy of the extension that
// already has them. The .test names used below have to lead to this computer, for example through /etc/hosts.
import assert from 'node:assert/strict'
import { join } from 'node:path'
import { execFileSync, spawn } from 'node:child_process'
import { get } from 'node:http'
import { buffer } from 'node:stream/consumers'
import { chmodSync, cpSync, mkdirSync, readFileSync, symlinkSync, writeFileSync } from 'node:fs'

import { Builder, By, until as when } from 'selenium-webdriver'
import { Options, ServiceBuilder } from 'selenium-webdriver/firefox.js'

import { at, cleanUp, fakeUrl, root, server, setupCode, step, until, work } from './stage.mjs'

const uuid = '6b1d3c2e-55aa-4c0f-9f0e-2f1f5d0c7a11'
let home // where the extension's own pages are
const page = (name) => home + name
const options = new Options()
  .addArguments('-headless')
  .setPreference('extensions.webextensions.uuids', JSON.stringify({ 'keeptrack@self-hosted.invalid': uuid }))
  // Answers "Allow" to the extension's permission prompts, which run in full otherwise.
  .setPreference('extensions.webextOptionalPermissionPrompts', false)
  .setPreference('network.dns.localDomains', 'keeptrack.test,www.animesite.test,player.cdn.test,shows.test')
  .setPreference('media.autoplay.default', 0)
// Floorp has this setting from the start; leaving it alone there proves that nobody has to change it.
if (!process.env.E2E_FIREFOX?.includes('floorp')) options.setPreference('xpinstall.signatures.required', false)
if (process.env.E2E_FIREFOX) options.setBinary(process.env.E2E_FIREFOX)

/** Starts Ladybird's driver with a browser that loads the extension. */
async function startLadybird() {
  const extension = join(work, 'extension')
  cpSync(join(root, 'extension'), extension, { recursive: true })
  const file = join(extension, 'manifest.json')
  const manifest = JSON.parse(readFileSync(file, 'utf8'))
  manifest.host_permissions = manifest.optional_host_permissions
  manifest.permissions.push(...manifest.optional_permissions)
  delete manifest.optional_host_permissions
  delete manifest.optional_permissions
  writeFileSync(file, JSON.stringify(manifest))
  // The driver takes no arguments for the browser. It starts the "ladybird" beside itself, so both get a folder of their own.
  const bin = join(work, 'ladybird', 'bin')
  mkdirSync(bin, { recursive: true })
  symlinkSync(join(process.env.E2E_LADYBIRD, 'lib'), join(work, 'ladybird', 'lib'))
  cpSync(process.env.E2E_LADYBIRD_DRIVER ?? join(process.env.E2E_LADYBIRD, 'bin', 'ladybird-driver'), join(bin, 'ladybird-driver'))
  writeFileSync(join(bin, 'ladybird'), `#!/bin/sh\nexec "${join(process.env.E2E_LADYBIRD, 'bin', 'ladybird')}" --load-extension="${extension}" "$@"\n`)
  chmodSync(join(bin, 'ladybird'), 0o755)
  ladybird = spawn(join(bin, 'ladybird-driver'), ['--port', '18099', '--force-cpu-painting'], { stdio: 'inherit' })
  await until('the driver', () => fetch('http://127.0.0.1:18099/status').then((r) => r.ok, () => false))
  return new Builder().usingServer('http://127.0.0.1:18099').forBrowser('ladybird').build()
}

let ladybird
let driver
try {
  driver = process.env.E2E_LADYBIRD ? await startLadybird() : await new Builder().forBrowser('firefox').setFirefoxOptions(options).setFirefoxService(new ServiceBuilder(process.env.E2E_GECKODRIVER).addArguments('--allow-system-access')).build()
  const wait = (locator) => driver.wait(when.elementLocated(locator), 8000)
  const see = async (locator) => driver.wait(when.elementIsVisible(await wait(locator)), 8000)
  // Not XPath, because Ladybird's driver has none.
  const button = (text) => By.js((wanted) => [...document.querySelectorAll('button')].find((b) => b.textContent.trim() === wanted) ?? null, text)
  const text = (part) => By.js((wanted) => [...document.querySelectorAll('body *')].findLast((e) => e.checkVisibility() && e.textContent.includes(wanted)) ?? null, part)
  const open = async (url) => {
    await driver.switchTo().newWindow('tab')
    await driver.get(url)
    return driver.getWindowHandle()
  }
  // Drivers may not open extension pages, so this reuses the tab that the extension opens after it is installed.
  let own
  const openOwn = async (name) => {
    await driver.switchTo().window(own)
    await driver.executeScript(`globalThis.before = true; location.assign(arguments[0])`, page(name))
    const there = () => driver.executeScript(`return !globalThis.before && document.readyState === 'complete' && location.href === arguments[0]`, page(name))
    await until(name, () => there().catch(() => false))
  }
  let web
  const items = async () => {
    const back = await driver.getWindowHandle()
    await driver.switchTo().window(web)
    const list = await driver.executeAsyncScript(`const done = arguments[0]; fetch('/api/v1/items').then((r) => r.json()).then(done, (e) => done([]))`)
    await driver.switchTo().window(back)
    return list
  }

  let code
  await step(ladybird ? 'the extension loads' : 'the packed extension installs for good, not only until the next start', async () => {
    if (!ladybird) {
      const file = join(work, 'keeptrack.xpi')
      // The download holds the address that it was asked for at, which is where “Connect” leads.
      const { hostname, port, host } = new URL(server)
      assert.equal(hostname, 'keeptrack.test')
      const download = await new Promise((resolve, reject) => get({ host: '127.0.0.1', port, path: '/keeptrack-extension.xpi', headers: { host } }, resolve).on('error', reject))
      writeFileSync(file, await buffer(download))
      assert.equal(await driver.installAddon(file, false), 'keeptrack@self-hosted.invalid')
    }
    own = await until('the welcome page', async () => {
      for (const handle of await driver.getAllWindowHandles()) {
        await driver.switchTo().window(handle)
        const address = await driver.getCurrentUrl()
        if (!address.endsWith('/options.html')) continue
        home = address.slice(0, -'options.html'.length)
        return handle
      }
    })
  })

  await step(ladybird ? 'it connects with a code' : 'it connects with one click', async () => {
    web = await open(server)
    await (await see(By.name('code'))).sendKeys(await setupCode())
    await driver.findElement(By.name('username')).sendKeys('sam')
    await driver.findElement(By.name('password')).sendKeys('correct horse')
    await driver.findElement(By.name('repeat')).sendKeys('correct horse')
    await driver.findElement(button('Create account')).click()
    await see(By.css('.welcome'))
    if (!ladybird) {
      await openOwn('options.html')
      const before = await driver.getAllWindowHandles()
      await (await see(By.id('home-connect'))).click()
      const opened = await until('the page of the server', async () => (await driver.getAllWindowHandles()).find((h) => !before.includes(h)))
      await driver.switchTo().window(opened)
      assert.equal(await driver.getCurrentUrl(), `${server}/connect/browser`)
      const name = await see(By.css('input[aria-label="Name for this browser"]'))
      assert.match(await name.getAttribute('value'), /^Firefox/)
      await driver.findElement(button('Allow')).click()
      await see(text('This browser is connected'))
      await driver.close()
      await openOwn('options.html')
      await see(text(`Connected to ${server}`))
      return
    }
    await driver.get(`${server}/settings`)
    await (await see(button('Create code'))).click()
    code = await (await see(By.css('input[aria-label="Connection code"]'))).getAttribute('value')
    await openOwn('options.html')
    await (await see(By.id('code'))).sendKeys(code)
    await driver.findElement(By.css('#connect button')).click()
    await see(text(`Connected to ${server}`))
  })

  let show
  await step('the popup recognises an episode and follows the site', async () => {
    show = await open(at('www.animesite.test', '/watch/frieren?n=5'))
    const address = await driver.getCurrentUrl()
    await openOwn('options.html')
    // A click on the toolbar button gives the popup one-time access to the page. In a tab it has to ask instead.
    if (!ladybird) await (await see(By.id('all-sites'))).click()
    await see(By.id('all-sites-done'))
    const tab = await until('the page', () =>
      driver.executeAsyncScript(`const [url, done] = arguments; browser.tabs.query({}).then((all) => done(all.find((t) => t.url === url)?.id))`, address),
    )
    await openOwn(`popup.html?tab=${tab}`)
    await see(By.id('save'))
    assert.equal(await driver.findElement(By.id('title')).getAttribute('value'), 'Sousou no Frieren')
    assert.equal(await driver.findElement(By.id('episode')).getAttribute('value'), '5')
    // Following is on from the start, but only for titles in the library.
    await (await see(By.id('add'))).click()
  })

  await step('a video in an embedded player saves progress', async () => {
    await driver.switchTo().window(show)
    await driver.switchTo().frame(await wait(By.css('iframe')))
    await driver.executeAsyncScript(`const done = arguments[0]; const v = document.querySelector('video'); v.currentTime = 1000; v.playbackRate = 8; v.play().then(() => done(), (e) => done(String(e)))`)
    await driver.switchTo().defaultContent()
    const item = await until('episode 5', async () => (await items()).find((i) => i.title.startsWith('Frieren') && i.progress_episode === 5), 50_000)
    assert.equal(item.total_episodes, 28)
  })

  await step('closing the tab saves the exact second, and a resume link jumps there', async () => {
    const player = async (script) => {
      await driver.switchTo().frame(await wait(By.css('iframe')))
      const value = await driver.executeScript(`const v = document.querySelector('video'); ${script}`)
      await driver.switchTo().defaultContent()
      return value
    }
    const frieren = async () => (await items()).find((i) => i.title.startsWith('Frieren'))
    await driver.get(at('www.animesite.test', '/watch/frieren?n=6'))
    await player('v.currentTime = 300; v.playbackRate = 8; return v.play()')
    await until('episode 6', async () => (await frieren()).current_episode === 6 && (await frieren()).position_seconds > 330, 30_000)
    await driver.sleep(2500)
    await driver.switchTo().window(show)
    // The browser tells the time four times a second, which is two seconds of video at this speed. People close tabs at normal speed.
    await player('v.playbackRate = 1')
    await driver.sleep(1000)
    const left = await player('return Math.floor(v.currentTime)')
    const read = Date.now()
    await driver.close()
    const latest = left + 1 + Math.ceil((Date.now() - read) / 1000) // it plays on until the tab is gone
    await driver.switchTo().window(web)
    let last
    const item = await until(`second ${left} to ${latest}`, async () => {
      const i = await frieren()
      last = i.position_seconds
      return last >= left && last <= latest ? i : null
    }, 5000).catch((error) => {
      throw new Error(`${error.message}, but second ${last} was saved`)
    })
    // The episode that this tab showed before must not come back.
    await driver.sleep(2000)
    assert.deepEqual([(await frieren()).current_episode, (await frieren()).position_seconds], [6, item.position_seconds])
    show = await open(item.resume_url)
    await until('the jump', async () => (await player('return Math.floor(v.currentTime)')) === item.position_seconds)
  })

  await step('open tabs are saved and closed', async () => {
    await open(at('shows.test', '/p?t=Dark%20S01E02'))
    await openOwn('tabs.html')
    await (await see(button('Read my open tabs'))).click()
    await (await see(button('Save and close tabs'))).click()
    await see(text("Saved: 1 new"))
    assert.ok((await items()).some((i) => i.title === 'Dark' && i.current_episode === 2))
  })
  await step('a book goes to Goodreads through its own import page', async () => {
    await driver.switchTo().window(web)
    const post = (path, body) =>
      driver.executeAsyncScript(`const [path, body, done] = arguments; fetch('/api/v1' + path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }).then((r) => r.json()).then(done)`, path, body)
    await post('/connections/goodreads', { profile: '42', push: true })
    await until('the shelves', async () => (await items()).some((i) => i.title === 'Dune Messiah'))
    await post('/capture', { page: { url: 'https://books.test/1', title: 'x' }, mode: 'save', kind: 'book', title: 'A Book Of Mine', status: 'planned' })
    await openOwn('popup.html')
    const before = await driver.getAllWindowHandles()
    await (await see(button('Send 1 book to Goodreads'))).click()
    const opened = await until('the import page', async () => (await driver.getAllWindowHandles()).find((h) => !before.includes(h)))
    await driver.switchTo().window(opened)
    await see(text("KeepTrack put 1 title into this form"))
    await see(text('keeptrack-books.csv'))
    await driver.findElement(button('Import')).click()
    await see(text("Imported."))
    assert.match(await (await fetch(`${fakeUrl}/imported/books`)).text(), /A Book Of Mine/)
  })
  if (!ladybird) {
    await step('a new version installed over the old one stays connected', async () => {
      const folder = join(work, 'newer')
      cpSync(join(root, 'extension'), folder, { recursive: true })
      const manifest = JSON.parse(readFileSync(join(folder, 'manifest.json'), 'utf8'))
      writeFileSync(join(folder, 'manifest.json'), JSON.stringify({ ...manifest, version: '999.0' }))
      const file = join(work, 'newer.xpi')
      execFileSync('zip', ['-qr', file, '.'], { cwd: folder })
      // The update closes the extension's own pages, and Firefox gives no other way in. The server sees whether it still reports.
      const uses = () =>
        driver.executeAsyncScript(`const done = arguments[0]; fetch('/api/v1/tokens').then((r) => r.json()).then((all) => done(all.map((t) => t.last_used_at).sort().at(-1)))`)
      await driver.switchTo().window(web)
      await driver.installAddon(file, false)
      const before = await uses()
      await until('a report from the new version', async () => (await uses()) !== before, 90_000)
    })
  }
  console.log('All steps passed.')
} catch (error) {
  console.error(error, await driver?.executeScript('return document.body.innerText').catch(() => ''))
  process.exitCode = 1
} finally {
  await driver?.quit().catch(() => undefined)
  ladybird?.kill()
  cleanUp()
}
process.exit()
