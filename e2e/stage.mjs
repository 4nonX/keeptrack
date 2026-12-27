// Starts the real server, the stand-in title services and a pretend streaming site.
import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { cpSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:http'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

export const root = join(import.meta.dirname, '..')
export const work = mkdtempSync(join(tmpdir(), 'keeptrack-e2e-'))
const database = process.env.E2E_DATABASE_URL
if (!database) throw new Error('Set E2E_DATABASE_URL to a database that may be emptied.')

const children = []
const run = (file, env = {}) => {
  const child = spawn(file, [], { env: { ...process.env, ...env }, stdio: ['ignore', 'pipe', 'pipe'] })
  child.stderr.pipe(process.stderr, { end: false })
  children.push(child)
  return child
}
export const step = async (name, fn) => {
  await fn()
  console.log(`ok  ${name}`)
}
export const until = async (what, fn, ms = 15_000) => {
  const end = Date.now() + ms
  for (;;) {
    const value = await fn()
    if (value) return value
    if (Date.now() > end) throw new Error(`Timed out waiting for ${what}`)
    await new Promise((r) => setTimeout(r, 250))
  }
}

execFileSync('psql', [database, '-qc', 'DROP SCHEMA public CASCADE; CREATE SCHEMA public'], { stdio: 'inherit' })
execFileSync('go', ['build', '-o', work, './cmd/keeptrack', './e2e/fakes'], { cwd: root, stdio: 'inherit' })
const fakes = run(join(work, 'fakes'))
export const fakeUrl = await new Promise((resolve) => fakes.stdout.once('data', (d) => resolve(String(d).trim())))
export const port = Number(process.env.E2E_PORT ?? 18080)
export const server = `http://keeptrack.test:${port}`
const serverEnv = {
  DATABASE_URL: database,
  KEEPTRACK_LISTEN: `:${port}`,
  KEEPTRACK_COVERS_DIR: join(work, 'covers'),
  KEEPTRACK_ALLOW_PRIVATE_ADDRESSES: 'true',
  KEEPTRACK_ANILIST_URL: `${fakeUrl}/anilist`,
  KEEPTRACK_TVMAZE_URL: `${fakeUrl}/tvmaze`,
  KEEPTRACK_CINEMETA_URL: `${fakeUrl}/cinemeta`,
  KEEPTRACK_YOUTUBE_URL: `${fakeUrl}/youtube`,
  KEEPTRACK_OPENLIBRARY_URL: `${fakeUrl}/openlibrary`,
  KEEPTRACK_TRACKERS_URL: fakeUrl,
}
let app
let log = ''
export async function startServer() {
  app = run(join(work, 'keeptrack'), serverEnv)
  app.stderr.on('data', (data) => (log += data))
  await until('the server', () => fetch(`http://127.0.0.1:${port}/healthz`).then((r) => r.ok, () => false))
}
/** The code that the first account asks for. */
export const setupCode = () => until('the setup code', () => / code=(\S+)\s/.exec(log)?.[1])
export async function stopServer() {
  const gone = new Promise((resolve) => app.once('exit', resolve))
  app.kill()
  await gone
}
await startServer()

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
  } else if (url.pathname.startsWith('/hidden/')) {
    // Like Miruro: the episode is only in the address, and the frame with the player sits in a web component.
    res.end(`<title>Watch Mushishi · Miruro</title><h1>Mushishi</h1><x-player></x-player><script>
      document.querySelector('x-player').attachShadow({ mode: 'open' }).innerHTML = '<iframe src="http://player.cdn.test:${site.address().port}/component${url.pathname.startsWith('/hidden/late/') ? '?late' : ''}" width="800" height="450" allow="autoplay"></iframe>'
    </script>`)
  } else if (url.pathname === '/component')
    res.end(`<body style="margin:0"><x-video></x-video><script>
      const show = () => (document.querySelector('x-video').attachShadow({ mode: 'open' }).innerHTML = '<video src="/video.webm" muted controls style="width:100%"></video>')
      if (!location.search) show()
    </script>`)
  else if (url.pathname.startsWith('/any/')) {
    // One page for each way in which sites hide a player or lose the start time.
    const way = url.pathname.split('/')[2]
    const name = way === 'named' ? '<title>Mushishi</title>' : `<title>${url.searchParams.get('t')} Episode ${url.searchParams.get('ep')}</title>`
    const player = `<video id="player" src="http://player.cdn.test:${site.address().port}/video.webm" muted style="width:100%"></video>`
    res.end(name + {
      closed: `<x-video></x-video><script>
        const inside = document.querySelector('x-video').attachShadow({ mode: 'closed' })
        inside.innerHTML = '${player}'
        globalThis.player = inside.firstChild
      </script>`,
      // The video is only drawn, never part of the page.
      loose: `<canvas></canvas><script>
        globalThis.player = document.createElement('video')
        player.muted = true
        player.src = '/video.webm'
        player.load()
      </script>`,
      inline: `<iframe width="800" height="450" allow="autoplay" srcdoc='${player}'></iframe>`,
      tidy: `<script>history.replaceState(null, '', location.pathname + location.search + '&lang=sub')</script>${player}`,
      named: `${player}<script>navigator.mediaSession.metadata = new MediaMetadata({ title: 'Episode 9', artist: location.hostname })</script>`,
      // From the second visit on, it goes back to the start after a moment, and later loads the video again.
      jumpy: `${player}<script>
        const video = document.querySelector('video')
        if (localStorage.visited) video.addEventListener('playing', () => {
          setTimeout(() => (video.currentTime = 0), 1500)
          setTimeout(() => { video.src = '/video.webm?again'; video.play() }, 3000)
        }, { once: true })
        localStorage.visited = true
      </script>`,
    }[way])
  } else if (url.pathname === '/odd')
    res.end('<title>Player</title><meta name="viewport" content="width=device-width"><div class="crumbs"><b class="show-name">Mushishi</b></div><ul class="list"><li>1</li><li class="on">14</li></ul>')
  else res.end(`<title>${url.searchParams.get('t') ?? 'Page'}</title>`)
})
await new Promise((resolve) => site.listen(0, '127.0.0.1', resolve))
export const at = (host, path) => `http://${host}:${site.address().port}${path}`

/** A copy of the extension for Chromium, and the folder it is in. */
export function testExtension() {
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
  return extension
}

/**
 * The extension's background script, once the extension has opened its options page after the installation.
 * Chromium shows that page in an empty tab if there is one, so a tab opened earlier could be taken over.
 */
export async function installed(context) {
  const worker = context.serviceWorkers()[0] ?? (await context.waitForEvent('serviceworker'))
  const options = new URL('/options.html', worker.url()).href
  await until('the options page after the installation', () => context.pages().some((p) => p.url() === options))
  return worker
}

export function cleanUp() {
  for (const child of children) child.kill('SIGINT')
  rmSync(work, { recursive: true, force: true })
}
