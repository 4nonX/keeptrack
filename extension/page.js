// Reads what a page says about itself, and finds its video players.

/** The inside of a web component, also when the site closed it to its own scripts. Browsers let extensions look there. */
globalThis.keeptrackInside = (element) => {
  if (element.shadowRoot || !(element instanceof HTMLElement)) return element.shadowRoot
  return globalThis.chrome?.dom?.openOrClosedShadowRoot?.(element) ?? element.openOrClosedShadowRoot ?? null
}

/** Like querySelectorAll, but also looks inside web components, where some sites put their player. */
globalThis.keeptrackFind = (selector, root = document) => [
  ...root.querySelectorAll(selector),
  ...[...root.querySelectorAll('*')].flatMap((element) => {
    const inside = globalThis.keeptrackInside(element)
    return inside ? globalThis.keeptrackFind(selector, inside) : []
  }),
]

/** Players often come from another address, which needs its own permission. Returns those addresses for this frame. */
globalThis.keeptrackPlayers = () => {
  const origins = globalThis
    .keeptrackFind('iframe')
    .filter((frame) => frame.clientWidth >= 300 && frame.clientHeight >= 160 && /^https?:/.test(frame.src))
    .map((frame) => new URL(frame.src).origin)
  return [...new Set(origins)].filter((origin) => origin !== location.origin)
}

globalThis.keeptrackReadPage = (rule) => {
  const meta = (...names) => {
    for (const name of names) {
      const content = document.querySelector(`meta[property="${name}"], meta[name="${name}"]`)?.content?.trim()
      if (content) return content
    }
    return ''
  }
  const absolute = (address) => {
    try {
      return address ? new URL(address, location.href).href : ''
    } catch {
      return ''
    }
  }
  const place = (address) => {
    const url = new URL(address, location.href)
    return url.pathname.replace(/\/$/, '') + url.search
  }

  // Apps that change pages without loading leave old metadata behind. After such a
  // change the metadata only counts when it names the current address.
  const loaded = performance.getEntriesByType('navigation')[0]?.name
  const moved = loaded !== undefined && place(loaded) !== place(location.href)
  const claimed = meta('og:url') || document.querySelector('link[rel="canonical"]')?.href || ''
  const fresh = !moved || (claimed !== '' && place(claimed) === place(location.href))

  const jsonLd = []
  if (fresh) {
    for (const script of document.querySelectorAll('script[type="application/ld+json"]')) {
      try {
        if (script.textContent.length < 200_000) jsonLd.push(JSON.parse(script.textContent))
      } catch {
        // Some sites publish broken JSON, which carries nothing usable.
      }
    }
  }

  const picked = (selector) => {
    try {
      return selector ? (document.querySelector(selector)?.textContent.replace(/\s+/g, ' ').trim().slice(0, 300) ?? '') : ''
    } catch {
      return ''
    }
  }

  // Episode lists usually mark the current entry.
  const hints = []
  const watching = /(?:watching|now playing|du schaust|aktuell)[^\n]{0,60}?(?:episode|ep\.?|folge)\s*#?\s*\d{1,4}/i.exec(document.body?.innerText.slice(0, 200_000) ?? '')
  if (watching) hints.push(watching[0])
  const about = /(?:^|[-_\s])(?:ep|eps|epi|episode|episodes|episodelist|folge|folgen)(?:[-_\s]|$)/i
  const nearEpisodes = (element) => {
    for (let node = element, depth = 0; node && depth < 4; node = node.parentElement, depth += 1) {
      if (about.test(`${node.getAttribute('class') ?? ''} ${node.id}`)) return true
    }
    return false
  }
  for (const element of document.querySelectorAll('[aria-current]:not([aria-current="false"]), .active, .current, .selected, .playing, .is-active')) {
    if (hints.length >= 6) break
    if (!nearEpisodes(element)) continue
    const { number, num, episode, ep } = element.dataset
    const text = [number, num, episode, ep].find((v) => /^\d{1,4}$/.test(v ?? '')) ?? element.textContent.replace(/\s+/g, ' ').trim()
    if (text && text.length <= 80) hints.push(text)
  }

  return {
    page: {
      url: location.href,
      title: document.title,
      heading: document.querySelector('h1')?.textContent.replace(/\s+/g, ' ').trim().slice(0, 300) ?? '',
      og_title: fresh ? meta('og:title', 'twitter:title') : '',
      og_type: fresh ? meta('og:type') : '',
      og_image: fresh ? absolute(meta('og:image:secure_url', 'og:image', 'twitter:image')) : '',
      og_description: fresh ? meta('og:description', 'description') : '',
      site_name: meta('og:site_name'),
      json_ld: jsonLd,
      episode_hints: hints,
      picked_title: picked(rule?.title_selector),
      picked_season: picked(rule?.season_selector),
      picked_episode: picked(rule?.episode_selector),
      has_video: globalThis.keeptrackFind('video').some((video) => Number.isFinite(video.duration) && video.duration >= 1200),
    },
  }
}

// Firefox hands the last value of an injected file back, and a function can not be copied.
undefined
