import { connection, ext, originPattern, parseCode, refreshRules, request } from './shared.js'

const $ = (id) => document.getElementById(id)
const everywhere = { origins: ['*://*/*'] }

async function show() {
  const to = await connection()
  $('state').textContent = to ? `Connected to ${to.server}` : ''
  $('settings').hidden = !to
  const { sites = {} } = await ext.storage.local.get('sites')
  $('sites').replaceChildren(
    ...Object.keys(sites)
      .sort()
      .map((site) => {
        const row = document.createElement('li')
        const name = document.createElement('strong')
        name.textContent = site
        const stop = document.createElement('button')
        stop.textContent = 'Stop following'
        stop.addEventListener('click', async () => {
          await ext.runtime.sendMessage({ type: 'unfollow', site })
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
    fail('That is not a connection code. Copy the whole line from KeepTrack’s settings.')
    return
  }
  if (!(await ext.permissions.request({ origins: [originPattern(to.server)] }))) {
    fail('The extension needs permission to talk to your server.')
    return
  }
  try {
    const status = await request(to, 'GET', '/status')
    if (!status.signed_in) {
      fail('KeepTrack does not know this code. Create a new one.')
      return
    }
    await ext.storage.local.set(to)
    await refreshRules()
    $('code').value = ''
    await show()
  } catch (error) {
    fail(error.message)
  }
})

$('tabs').addEventListener('click', () => void ext.tabs.create({ url: ext.runtime.getURL('tabs.html') }))
$('all-sites').addEventListener('click', async () => {
  await ext.permissions.request(everywhere)
  await show()
})

void show()
