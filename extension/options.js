import { connection, connectTo, everywhere, ext, originPattern, parseCode } from './shared.js'

const $ = (id) => document.getElementById(id)

async function show() {
  const to = await connection()
  $('state').textContent = to ? `Connected to ${to.server}` : ''
  $('settings').hidden = !to
  const { sites = {}, followAll = true } = await ext.storage.local.get(['sites', 'followAll'])
  $('follow-all').checked = followAll
  $('sites').replaceChildren(
    ...Object.keys(sites)
      .sort()
      .map((site) => {
        const row = document.createElement('li')
        const name = document.createElement('strong')
        name.textContent = sites[site].off ? `${site} (off)` : site
        const stop = document.createElement('button')
        stop.textContent = sites[site].off ? 'Turn on again' : 'Stop following'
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
    fail('That is not a connection code. Copy the whole line from KeepTrack’s settings.')
    return
  }
  if (!(await ext.permissions.request({ origins: [originPattern(to.server)] }))) {
    fail('The extension needs permission to talk to your server.')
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

$('follow-all').addEventListener('change', async () => {
  await ext.storage.local.set({ followAll: $('follow-all').checked })
  await ext.runtime.sendMessage({ type: 'finish-following' })
})
$('tabs').addEventListener('click', () => void ext.tabs.create({ url: ext.runtime.getURL('tabs.html') }))
$('all-sites').addEventListener('click', async () => {
  await ext.permissions.request(everywhere)
  await show()
})

void show()
