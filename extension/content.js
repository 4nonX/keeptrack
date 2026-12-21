// Watches videos on followed sites. Runs in every frame, because players are often embedded.

if (!globalThis.keeptrackWatching) {
  globalThis.keeptrackWatching = true
  const ext = globalThis.browser ?? globalThis.chrome
  const checkEvery = 5
  const reportEvery = 15
  const settleTime = 30 // seconds of real playback before anything is reported
  const shortest = 120 // shorter videos are adverts and trailers

  let current = null

  const videos = () => {
    const found = [...document.querySelectorAll('video')]
    if (found.length > 0) return found
    // Some players hide their video inside web components.
    const roots = [...document.querySelectorAll('*')].map((element) => element.shadowRoot).filter(Boolean)
    return roots.flatMap((root) => [...root.querySelectorAll('video')])
  }

  const report = () => {
    if (!current || current.played < settleTime || current.position === current.reported) return
    current.reported = current.position
    current.sinceReport = 0
    ext.runtime.sendMessage({ type: 'playing', position: Math.floor(current.position), duration: Math.floor(current.duration) }).catch(() => {
      // The extension was updated or removed. This copy has nothing left to talk to.
      clearInterval(timer)
    })
  }

  const check = () => {
    const video = videos()
      .filter((v) => Number.isFinite(v.duration) && v.duration >= shortest && v.readyState > 0)
      .sort((a, b) => Number(a.paused) - Number(b.paused) || b.duration - a.duration)[0]
    if (!video) return
    const key = `${video.currentSrc}|${Math.round(video.duration)}|${location.pathname}${location.search}`
    if (current?.key !== key) {
      current = { key, position: video.currentTime, duration: video.duration, played: 0, sinceReport: 0, reported: -1 }
      return
    }
    const step = video.currentTime - current.position
    current.position = video.currentTime
    if (step > 0 && step <= checkEvery * Math.max(1, video.playbackRate) * 2.5) {
      current.played += step
      current.sinceReport += checkEvery
      if (current.sinceReport >= reportEvery || video.ended) report()
    } else if (video.paused || video.ended) {
      report()
    }
  }

  const timer = setInterval(check, checkEvery * 1000)
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'hidden') {
      check()
      report()
    }
  })

  ext.runtime.onMessage.addListener((message, _sender, reply) => {
    if (message.type === 'read-page' && globalThis.keeptrackReadPage) reply(globalThis.keeptrackReadPage(message.rule))
  })
}

// Firefox hands the last value of an injected file back, and a function can not be copied.
undefined
