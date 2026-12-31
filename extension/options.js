import { t, translatePage } from './language.js'
import { connectAt, connection, connectTo, everywhere, ext, homeServer, originPattern, parseCode, request } from './shared.js'

await translatePage()

const $ = (id) => document.getElementById(id)

let home = '' // the server that "Connect" leads to

/** Offers a connection only when there is something to connect. Browsers open this page again when they start, which must not look like a lost connection. */
async function offer(needed) {
  home = needed ? await homeServer() : ''
  $('home').hidden = !home
  $('home-problem').hidden = true
  if (home) $('home-connect').textContent = t('Connect to {name}', { name: new URL(home).host })
  // Without an address the code is the only way.
  $('connect').hidden = !needed || home !== ''
  $('again').hidden = !$('connect').hidden
  $('other-code').textContent = needed ? t('Use a connection code instead') : t('Use another code')
}

/** Asks the server whether it still knows this browser. */
async function check(to) {
  let trouble = ''
  let refused = false
  try {
    refused = !(await request(to, 'GET', '/status')).signed_in
    if (refused) trouble = t('KeepTrack no longer accepts this browser, for example because it was disconnected in the settings or the password was changed. Connect it again.')
  } catch (error) {
    trouble = `${error.message} ${t('This browser keeps its connection and tries again by itself.')}`
  }
  if ((await connection())?.token !== to.token) return // connected with another code meanwhile
  $('trouble').textContent = trouble
  $('trouble').hidden = !trouble
  if (refused) {
    $('heading').textContent = t('Connect this browser to KeepTrack')
    $('state').textContent = ''
    await offer(true)
  }
}

async function show() {
  const to = await connection()
  $('heading').textContent = to ? t('This browser is connected') : t('Connect this browser to KeepTrack')
  $('state').textContent = to ? t('Connected to {name}', { name: to.server }) : ''
  $('trouble').hidden = true
  await offer(!to)
  if (to) void check(to)
  $('settings').hidden = !to
  const { sites = {}, followAll = true } = await ext.storage.local.get(['sites', 'followAll'])
  $('follow-all').checked = followAll
  $('sites').replaceChildren(
    ...Object.keys(sites)
      .sort()
      .map((site) => {
        const row = document.createElement('li')
        const name = document.createElement('strong')
        name.textContent = sites[site].off ? t('{site} (off)', { site }) : site
        const stop = document.createElement('button')
        stop.textContent = sites[site].off ? t('Turn on again') : t('Stop following')
        stop.addEventListener('click', async () => {
          await ext.runtime.sendMessage({ type: sites[site].off ? 'follow-again' : 'unfollow', site })
          await show()
        })
        row.append(name, stop)
        return row
      }),
  )
  const all = await ext.permissions.contains(everywhere)
  $('all-sites').hidden = all
  $('all-sites-done').hidden = !all
}

$('connect').addEventListener('submit', async (event) => {
  event.preventDefault()
  const fail = (text) => {
    $('problem').textContent = text
    $('problem').hidden = !text
  }
  fail('')
  const to = parseCode($('code').value)
  if (!to) {
    fail(t('That is not a connection code. Copy the whole line from KeepTrack’s settings.'))
    return
  }
  if (!(await ext.permissions.request({ origins: [originPattern(to.server)] }))) {
    fail(t('The extension needs permission to talk to your server.'))
    return
  }
  try {
    await connectTo(to)
    $('code').value = ''
    await show()
  } catch (error) {
    fail(error.message)
  }
})

$('other-code').addEventListener('click', () => {
  $('home').hidden = true
  $('again').hidden = true
  $('connect').hidden = false
  $('code').focus()
})

$('home-connect').addEventListener('click', async () => {
  $('home-problem').hidden = true
  try {
    await connectAt(home)
  } catch (error) {
    $('home-problem').textContent = error.message
    $('home-problem').hidden = false
  }
})

$('follow-all').addEventListener('change', async () => {
  await ext.storage.local.set({ followAll: $('follow-all').checked })
  await ext.runtime.sendMessage({ type: 'finish-following' })
})
$('tabs').addEventListener('click', () => void ext.tabs.create({ url: ext.runtime.getURL('tabs.html') }))
$('all-sites').addEventListener('click', async () => {
  await ext.permissions.request(everywhere)
  await show()
})

$('version').textContent = t('KeepTrack extension {version}', { version: ext.runtime.getManifest().version })

// The popup can connect this browser while this page is open.
ext.storage.onChanged.addListener((changes, area) => {
  if (area === 'local' && (changes.server || changes.token)) void show()
})

void show()
