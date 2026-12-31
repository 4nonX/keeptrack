import { t, translatePage } from './language.js'
import { clock, everywhere, ext, followed, siteKey } from './shared.js'

await translatePage()

const $ = (id) => document.getElementById(id)
const address = decodeURIComponent(location.hash.slice(1))
const site = siteKey(address) // empty unless it is a web address
const at = /[#?&]keeptrack-t=(\d+)$/.exec(address)

if (site && at) {
  $('heading').textContent = t('Continue at {time}', { time: clock(Number(at[1])) })
  $('site').textContent = site
  $('open').href = address
  $('follow').addEventListener('click', async () => {
    if (!(await ext.permissions.request(everywhere))) {
      $('message').textContent = t('Without access, the video starts at the beginning.')
      $('message').hidden = false
      return
    }
    if (!(await followed(address))) {
      const { sites = {} } = await ext.storage.local.get('sites')
      sites[site] = { add: true }
      await ext.storage.local.set({ sites })
    }
    await ext.runtime.sendMessage({ type: 'finish-following' })
    await ext.runtime.sendMessage({ type: 'resume-at', at: Number(at[1]), url: address })
    location.replace(address)
  })
}
