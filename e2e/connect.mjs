// Imports files and connects accounts the way a person does, with stand-ins for the other services.
//
//   E2E_DATABASE_URL=postgres://… E2E_PORT=18082 npm run test:connect
//
// The database is emptied first. With a port and database of its own this can run next to the other tests.
import assert from 'node:assert/strict'
import { mkdirSync, readFileSync, rmSync } from 'node:fs'
import { join } from 'node:path'

import { chromium } from 'playwright'

import { cleanUp, fakeUrl, server, setupCode, step, until } from './stage.mjs'

const shots = join(import.meta.dirname, 'shots', 'connect')
rmSync(shots, { recursive: true, force: true })
mkdirSync(shots, { recursive: true })

const goodreads = `Book Id,Title,Author,Author l-f,Additional Authors,ISBN,ISBN13,My Rating,Average Rating,Publisher,Binding,Number of Pages,Year Published,Original Publication Year,Date Read,Date Added,Bookshelves,Bookshelves with positions,Exclusive Shelf,My Review,Spoiler,Private Notes,Read Count,Owned Copies
44767458,"Dune (Dune, #1)",Frank Herbert,"Herbert, Frank",,"=""0441013597""","=""9780441013593""",5,4.27,Ace,Paperback,658,2019,1965,2024/03/10,2024/01/02,,,read,,,,1,0
44492285,"Dune Messiah (Dune, #2)",Frank Herbert,"Herbert, Frank",,"=""""","=""""",0,3.90,Ace,Paperback,,2019,1969,,2024/03/11,currently-reading,currently-reading (#1),currently-reading,,,,1,0
`

let browser
const problems = []
try {
  browser = await chromium.launch({ channel: 'chromium', args: ['--host-resolver-rules=MAP *.test 127.0.0.1'], ...(process.env.E2E_BROWSER ? { executablePath: process.env.E2E_BROWSER, channel: undefined } : {}) })
  const context = await browser.newContext({ viewport: { width: 1320, height: 1000 }, colorScheme: 'dark', acceptDownloads: true, locale: 'de-DE' })
  context.setDefaultTimeout(12_000)
  const web = await context.newPage()
  web.on('pageerror', (e) => problems.push(e.message))
  web.on('console', (m) => m.type() === 'error' && problems.push(m.text()))
  const items = () => web.evaluate(() => fetch('/api/v1/items').then((r) => r.json()))
  const find = async (title) => (await items()).find((i) => i.title === title)
  const account = (service) => fetch(`${fakeUrl}/accounts/${service}`).then((r) => r.json())
  const section = (name) => web.getByRole('region', { name, exact: true })

  const inView = (what) => what.evaluate((e) => { const { top, bottom } = e.getBoundingClientRect(); return top >= 0 && bottom <= innerHeight })

  await web.goto(server)
  await web.getByLabel('Setup code').fill(await setupCode())
  await web.getByLabel('User name').fill('sam')
  await web.getByLabel('Password', { exact: true }).fill('correct horse')
  await web.getByLabel('Repeat password').fill('correct horse')
  await web.getByRole('button', { name: 'Create account' }).click()
  await web.getByRole('heading', { name: 'Your library is empty' }).waitFor()

  await step('a Goodreads file brings in books with covers', async () => {
    await web.getByRole('link', { name: 'Import', exact: true }).click()
    await web.locator('input[type=file][accept*=".zip"]').setInputFiles({ name: 'goodreads_library_export.csv', mimeType: 'text/csv', buffer: Buffer.from(goodreads) })
    const outcome = web.getByText('Goodreads import finished: 2 added')
    await outcome.waitFor()
    assert.ok(await inView(outcome), 'the outcome is outside of the window')
    await web.screenshot({ path: join(shots, 'import-window.png') })
    await web.locator('input[type=file][accept*=".zip"]').setInputFiles({ name: 'other.csv', mimeType: 'text/csv', buffer: Buffer.from('a,b\n1,2\n') })
    const refusal = web.getByRole('alert').filter({ hasText: 'KeepTrack does not know this file' })
    await refusal.waitFor()
    assert.ok(await inView(refusal), 'the refusal is outside of the window')
    assert.equal(await outcome.count(), 0)
    await web.screenshot({ path: join(shots, 'import.png'), fullPage: true })
    await until('the covers', async () => (await items()).filter((i) => i.cover).length === 2)
    const dune = await find('Dune')
    assert.equal(dune.kind, 'book')
    assert.equal(dune.status, 'completed')
    assert.equal(dune.rating, 10)
  })

  await step('a book shows its author and takes page numbers', async () => {
    await web.getByRole('link', { name: 'Watch', exact: true }).click()
    await web.getByRole('link', { name: 'Dune Messiah' }).last().click()
    await web.getByText('by Frank Herbert').waitFor()
    await web.getByLabel('On page').fill('64')
    await web.getByRole('button', { name: 'Save', exact: true }).click()
    await web.getByRole('img', { name: 'Page 64 of 256' }).waitFor()
    assert.equal(await web.getByLabel('Status', { exact: true }).evaluate((s) => s.selectedOptions[0].textContent), 'Reading')
    await web.screenshot({ path: join(shots, 'book.png') })
    await web.getByRole('link', { name: 'Watch', exact: true }).click()
    await web.getByText('Frank Herbert, page 64 of 256').waitFor()
    await web.screenshot({ path: join(shots, 'home.png') })
  })

  await step('books can be searched and added', async () => {
    await web.goto(`${server}/add?q=dune`)
    const hit = web.getByRole('listitem').filter({ hasText: 'Somebody Else' })
    await hit.getByRole('button', { name: 'Want to read' }).click()
    await web.getByText('by Somebody Else').waitFor()
  })

  await step('AniList connects with its token and both sides catch up', async () => {
    await web.evaluate(() =>
      fetch('/api/v1/capture', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ page: { url: 'https://anime.test/f-10', title: 'Sousou no Frieren Episode 10' }, mode: 'watched' }) }),
    )
    await until('the match', async () => (await items()).some((i) => i.provider === 'anilist'))
    await web.goto(`${server}/settings`)
    await web.getByRole('link', { name: 'Connect services' }).click()
    const s = section('AniList')
    await s.getByRole('button', { name: 'Connect AniList' }).click()
    await s.getByLabel('Client ID').fill('4711')
    await web.screenshot({ path: join(shots, 'setup.png'), fullPage: true })
    await s.getByRole('button', { name: 'Continue' }).click()
    const [approval] = await Promise.all([context.waitForEvent('page'), s.getByRole('link', { name: 'Open AniList' }).click()])
    const token = await approval.locator('body').innerText()
    await approval.close()
    await s.getByLabel('Token').fill('nonsense')
    await s.getByRole('button', { name: 'Finish' }).click()
    await web.getByText('The service did not accept that login').waitFor()
    await s.getByLabel('Token').fill(token.trim())
    await s.getByRole('button', { name: 'Finish' }).click()
    await s.getByText('sam-ani').waitFor()
    await until('the anime from AniList', async () => (await find('Mushishi'))?.progress_episode === 9)
    await until('the progress on AniList', async () => (await account('anilist'))['1']?.progress === 10)
  })

  await step('MyAnimeList sends the person back by itself', async () => {
    const s = section('MyAnimeList')
    await s.getByRole('button', { name: 'Connect MyAnimeList' }).click()
    await s.getByText(`${server}/connect/myanimelist`).waitFor()
    await s.getByLabel('Client ID').fill('sam')
    await s.getByRole('button', { name: 'Continue' }).click()
    await s.getByText('MyAnimeList does not know this client ID').waitFor()
    await web.screenshot({ path: join(shots, 'refused.png') })
    await s.getByLabel('Client ID').fill('mal-client')
    await s.getByLabel('Also send my progress').uncheck()
    await s.getByRole('button', { name: 'Continue' }).click()
    const [back] = await Promise.all([context.waitForEvent('page'), s.getByRole('link', { name: 'Open MyAnimeList' }).click()])
    await back.getByRole('heading', { name: 'Connected services' }).waitFor()
    await back.close()
    await s.getByText('sam-mal').waitFor()
    assert.equal(await s.getByLabel('Send my progress').isChecked(), false)
    await until('the anime from MyAnimeList', async () => (await find('Hero Story'))?.status === 'completed')
    assert.equal((await account('myanimelist'))['101'], undefined)
  })

  await step('Trakt connects with a code, and new progress is sent', async () => {
    const s = section('Trakt')
    await s.getByRole('button', { name: 'Connect Trakt' }).click()
    await s.getByLabel('Client ID').fill('trakt-client')
    await s.getByLabel('Client secret').fill('trakt-secret')
    await s.getByRole('button', { name: 'Continue' }).click()
    await s.getByText('ABCD-1234').waitFor()
    await web.screenshot({ path: join(shots, 'code.png'), fullPage: true })
    await s.getByText('sam-trakt').waitFor({ timeout: 25_000 })
    const dark = await until('the show from Trakt', async () => {
      const show = await find('Dark')
      return show?.progress_episode === 2 && show.provider === 'tvmaze' ? show : null
    })
    await web.evaluate((id) => fetch(`/api/v1/items/${id}/advance`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"delta":1}' }), dark.id)
    await until('the check to end', () => s.getByRole('button', { name: 'Check now' }).isEnabled())
    await s.getByRole('button', { name: 'Check now' }).click()
    await until('the episode on Trakt', async () => (await account('trakt'))['1'].seen === 3)
  })

  await step('Letterboxd and Goodreads profiles are followed', async () => {
    const films = section('Letterboxd')
    await films.getByLabel('User name or profile address').fill('https://letterboxd.com/sam/')
    await films.getByRole('button', { name: 'Follow' }).click()
    await until('the film', async () => (await find('The Matrix'))?.rating === 9)
    const books = section('Goodreads')
    await books.getByLabel('Address of your profile').fill('https://www.goodreads.com/user/show/99-private')
    await books.getByRole('button', { name: 'Follow' }).click()
    await books.getByText('Goodreads does not show this profile').waitFor()
    await books.getByRole('button', { name: 'Disconnect' }).click()
    await books.getByRole('button', { name: 'Disconnect, keep my library' }).click()
    await books.getByLabel('Address of your profile').fill('https://www.goodreads.com/user/show/42-sam')
    await books.getByRole('button', { name: 'Follow' }).click()
    await books.getByText('received').waitFor()
    assert.equal((await items()).filter((i) => i.title === 'Dune').length, 2, 'the file, the profile and the search agree on the books')
    await web.screenshot({ path: join(shots, 'connected.png'), fullPage: true })
  })

  await step('lists can be taken to Letterboxd and Goodreads', async () => {
    const [file] = await Promise.all([web.waitForEvent('download'), web.getByRole('link', { name: 'your seen films' }).click()])
    assert.match(readFileSync(await file.path(), 'utf8'), /^tmdbID,imdbID,Title,Year,Rating10,WatchedDate,Tags\n603,tt0133093,The Matrix,1999,9,2026-12-01,/)
    const [books] = await Promise.all([web.waitForEvent('download'), web.getByRole('link', { name: 'your books' }).click()])
    assert.match(readFileSync(await books.path(), 'utf8'), /\nDune,Frank Herbert,9780441013593,5,/)
  })

  await step('a failure in a dialog shows on top of it', async () => {
    await web.goto(`${server}/item/${(await find('The Matrix')).id}`)
    await web.getByRole('button', { name: 'Wrong show? Match again' }).click()
    await web.route('**/api/v1/items/*/match', (route) => route.fulfill({ status: 502, contentType: 'application/json', body: '{"error":"The metadata service did not answer."}' }))
    await web.getByRole('dialog').getByRole('button', { name: 'This one' }).first().click()
    const toast = web.getByText('The metadata service did not answer.')
    await toast.waitFor()
    await web.screenshot({ path: join(shots, 'dialog.png') })
    assert.ok(await toast.evaluate((e) => e.parentElement.matches(':popover-open')), 'the dialog covers the message')
    await web.unroute('**/api/v1/items/*/match')
    await web.getByRole('button', { name: 'Close' }).click()
  })

  await step('a second person gets a library and services of their own', async () => {
    const mine = JSON.stringify((await items()).map((i) => [i.id, i.title, i.status, i.progress_episode, i.rating]))
    await web.goto(`${server}/settings`)
    const people = section('People')
    await people.getByLabel('Name of the new person').fill('alex')
    await people.getByLabel('Their first password').fill('battery staple')
    await people.getByRole('button', { name: 'Add person' }).click()
    await people.getByRole('button', { name: 'Remove alex' }).waitFor()
    await people.scrollIntoViewIfNeeded()
    await people.screenshot({ path: join(shots, 'people.png') })

    const theirs = await browser.newContext({ viewport: { width: 1320, height: 1000 }, colorScheme: 'light' })
    theirs.setDefaultTimeout(12_000)
    const other = await theirs.newPage()
    other.on('pageerror', (e) => problems.push(e.message))
    await other.goto(server)
    await other.getByLabel('User name').fill('alex')
    await other.getByLabel('Password', { exact: true }).fill('battery staple')
    await other.getByRole('button', { name: 'Sign in' }).click()
    await other.getByRole('heading', { name: 'Your library is empty' }).waitFor()
    await other.goto(`${server}/settings`)
    await other.getByText('Signed in as alex.').waitFor()
    assert.equal(await other.getByRole('region', { name: 'People' }).count(), 0)
    await other.goto(`${server}/connections`)
    await other.getByRole('button', { name: 'Connect AniList' }).waitFor()
    const books = other.getByRole('region', { name: 'Goodreads', exact: true })
    await books.getByLabel('Address of your profile').fill('42')
    await books.getByRole('button', { name: 'Follow' }).click()
    await books.getByText('received').waitFor()
    const list = () => other.evaluate(() => fetch('/api/v1/items').then((r) => r.json()))
    const got = await until('the books', async () => ((await list()).length >= 3 ? list() : null))
    assert.deepEqual(got.map((i) => i.title).sort(), ['Dune', 'Dune Messiah', "The World's Own"])
    assert.equal(JSON.stringify((await items()).map((i) => [i.id, i.title, i.status, i.progress_episode, i.rating])), mine)

    await people.getByRole('button', { name: 'Remove alex' }).click()
    await web.screenshot({ path: join(shots, 'remove.png') })
    await people.getByRole('button', { name: 'Delete alex and their library' }).click()
    await people.getByRole('button', { name: /alex/ }).first().waitFor({ state: 'detached' })
    assert.equal(await other.evaluate(() => fetch('/api/v1/items').then((r) => r.status)), 401)
    await theirs.close()
  })

  await step('the page fits a phone', async () => {
    await web.setViewportSize({ width: 390, height: 844 })
    await web.goto(`${server}/connections`)
    await section('AniList').getByText('sam-ani').waitFor()
    // This browser is German, but the sentences around the times are English.
    await section('AniList').getByText(/this minute|minutes? ago/).waitFor()
    assert.ok(await web.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'wider than the screen')
    await web.screenshot({ path: join(shots, 'phone.png') })
  })

  // Expected refusals: a file of no known service, the wrong AniList token, the wrong client ID, and the pretended outage.
  const unexpected = problems.filter((p) => !p.includes('400 (Bad Request)') && !p.includes('502 (Bad Gateway)'))
  assert.deepEqual(unexpected, [], 'the web app logged errors')
  console.log('Everything works.')
} finally {
  await browser?.close()
  cleanUp()
}
process.exit()
