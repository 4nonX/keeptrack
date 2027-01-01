// Watches videos on followed sites. Runs in every frame, because players are often embedded.

// An update of the extension leaves the copy before it in open pages, cut off from everything. Only one that still works counts.
if (typeof globalThis.keeptrackWatching !== 'function' || !globalThis.keeptrackWatching()) {
  const ext = globalThis.browser ?? globalThis.chrome
  const watching = () => Boolean(ext.runtime?.id)
  globalThis.keeptrackWatching = watching
  const checkEvery = 5
  const reportEvery = 10
  const settleTime = 30 // seconds of real playback before anything is reported
  const earliest = 30 // a video paused before this second has nothing to resume
  const shortest = 120 // shorter videos are adverts and trailers
  const mark = /[#?&]keeptrack-t=(\d+)$/ // what the server adds to links that continue a video

  const between = 1000 // milliseconds between two tries to move the player
  const guardFor = 10_000 // milliseconds in which a player that continued may not go back by itself

  let current = null
  /** Videos that the page plays without having put them into the page. */
  const loose = new Set()
  let touched = 0 // when the person last clicked or pressed something in this frame

  /** False once the extension was updated or removed. This copy then has nothing left to talk to, and leaves the page alone. */
  const working = () => {
    if (watching()) return true
    clearInterval(timer)
    return false
  }

  const send = async (message) => {
    try {
      return await ext.runtime.sendMessage(message)
    } catch {
      clearInterval(timer)
    }
  }

  let line = null
  let told = -1
  /** Tells the background script every second where the video is. It saves the last one when this frame disappears. */
  const tell = () => {
    const position = Math.floor(current.position)
    if (current.played < settleTime || position === told) return
    told = position
    try {
      if (!line) {
        line = ext.runtime.connect({ name: 'position' })
        line.onDisconnect.addListener(() => (line = null))
      }
      line.postMessage({ id: current.id, at: Date.now(), position, duration: Math.floor(current.duration) })
    } catch {
      line = null // opened again at the next second
    }
  }

  /**
   * Sends the position. `leaving` means that the page may already show something else.
   * `paused` means that the person stopped a video that was playing, which counts from the start.
   */
  const report = (leaving = false, paused = false) => {
    const enough = paused ? current?.played > 0 && current.position >= earliest : current?.played >= settleTime
    if (!enough || current.position === current.reported) return
    current.reported = current.position
    current.sinceReport = 0
    void send({ type: 'playing', id: current.id, at: Date.now(), leaving, position: Math.floor(current.position), duration: Math.floor(current.duration), names: nowPlaying() })
  }

  /** What the site tells the browser for its media controls: often the episode, sometimes the show. */
  const nowPlaying = () => {
    const { title = '', artist = '', album = '' } = navigator.mediaSession?.metadata ?? {}
    return [title, album, artist].map((name) => name.trim().slice(0, 300)).filter((name) => name && !location.hostname.endsWith(name.toLowerCase())) // players name themselves there, too
  }

  const keyOf = (video) => `${video.currentSrc}|${Math.round(video.duration)}|${location.pathname}${location.search}`

  /** A video that was in the page and was taken out. One that never was in it can still be playing. */
  const gone = (video) => current.attached && !video.isConnected

  /** Whether the player could go to this second by now. */
  const reaches = ({ seekable }, at) => Array.from({ length: seekable.length }, (_, i) => seekable.start(i) <= at && at <= seekable.end(i)).some(Boolean)

  /** Moves the player to where a link from KeepTrack points. Players may jump back while they load, so this insists for a while. */
  const resume = (video) => {
    if (!current?.resume || current.video !== video) return
    const wanted = current.resume
    if (Math.abs(video.currentTime - wanted.at) <= 3 || Date.now() - wanted.tried < between) return
    if (!reaches(video, wanted.at)) {
      // Trying now would end at the start. If the video plays on for a minute without getting ready, it never will.
      wanted.since ||= video.paused ? 0 : Date.now()
      if (wanted.since && Date.now() - wanted.since > 60_000) current.resume = null
      return
    }
    if (wanted.tries >= 5) {
      current.resume = null
      return
    }
    wanted.tries += 1
    wanted.tried = Date.now()
    video.currentTime = wanted.at
  }

  /** The video continued where it should. Players may still load again or apply a place of their own, so it is watched a little longer. */
  const settle = (video) => {
    current.resume = null
    current.guard = { from: Date.now(), last: video.currentTime, undone: 0 }
  }

  /** Takes back a jump towards the start that the person did not make. Returns whether it did. */
  const holdPlace = (video) => {
    const { guard } = current
    if (!guard) return false
    const back = guard.last - video.currentTime > 5
    if (Date.now() - guard.from > guardFor || touched > guard.from || (back && guard.undone >= 3)) {
      current.guard = null
      void send({ type: 'resumed' })
      return false
    }
    if (!back) {
      guard.last = video.currentTime
      return false
    }
    guard.undone += 1
    video.currentTime = guard.last
    return true
  }

  /** Seconds that really played, up to now. */
  const playedSoFar = ({ played }) => Array.from({ length: played.length }, (_, i) => played.end(i) - played.start(i)).reduce((sum, part) => sum + part, 0)

  const begin = (video, key) => {
    // The first video here may have played, and even stopped, before anything looked. Later ones could count what belonged to the page before.
    const before = current ? playedSoFar(video) : 0
    current = {
      id: `${Date.now()}-${Math.random()}`,
      key,
      video,
      attached: video.isConnected,
      position: video.currentTime,
      checked: video.currentTime,
      duration: video.duration,
      before,
      played: playedSoFar(video) - before,
      sinceReport: 0,
      reported: -1,
      noted: false,
      resume: null,
      guard: null,
    }
    // Media events inside a web component, or outside of the page, don't reach the window.
    if (video.getRootNode() !== document) {
      video.addEventListener('timeupdate', onTime)
      video.addEventListener('pause', onPause)
      video.addEventListener('loadedmetadata', onLoad)
      video.addEventListener('playing', onLoad)
    }
    const started = current
    void send({ type: 'resume-point' }).then((answer) => {
      if (current !== started || !(answer?.at > 0) || answer.at >= video.duration) return
      started.resume = { at: answer.at, tries: 0, tried: 0, since: 0 }
      resume(video)
    })
  }

  let shown = ''
  /** Tells the background script which other addresses players come from, in case it may not see them. */
  const showPlayers = () => {
    const players = globalThis.keeptrackPlayers()
    if (players.join() === shown) return
    shown = players.join()
    if (players.length > 0) void send({ type: 'players', players })
  }

  const check = () => {
    if (!working()) return
    showPlayers()
    for (const video of loose) if (video.isConnected) loose.delete(video) // the search finds it from now on
    const video = [...globalThis.keeptrackFind('video'), ...loose]
      .filter((v) => Number.isFinite(v.duration) && v.duration >= shortest && v.readyState > 0)
      .sort((a, b) => Number(a.paused) - Number(b.paused) || b.duration - a.duration)[0]
    if (!video) return
    const key = keyOf(video)
    if (current?.key !== key || current.video !== video) {
      report(true)
      begin(video, key)
      return
    }
    current.attached ||= video.isConnected
    if (holdPlace(video)) return
    const step = video.currentTime - current.checked
    current.position = current.checked = video.currentTime
    resume(video)
    if (step > 0 && step <= checkEvery * Math.max(1, video.playbackRate) * 2.5) {
      current.played += step
      current.sinceReport += checkEvery
      if (!current.noted) {
        current.noted = true
        void send({ type: 'started', id: current.id })
      }
      if (current.sinceReport >= reportEvery || video.ended) report()
    } else if (!current.resume && (video.paused || video.ended)) {
      report(false, true)
    }
  }

  /** Follows the position between checks, so that the last one is exact. */
  const onTime = (event) => {
    const video = event.target
    if (current?.video !== video || !working()) return
    if (current.key !== keyOf(video)) {
      check()
      return
    }
    if (holdPlace(video)) return
    current.position = video.currentTime
    if (!current.resume) tell()
    else resume(video)
    if (current.resume && !video.paused && video.currentTime > current.resume.at + 1 && video.currentTime < current.resume.at + 30) {
      // It really continued there, so the position counts from now on.
      settle(video)
      current.played = Math.max(current.played, settleTime)
      if (!current.noted) {
        current.noted = true
        void send({ type: 'started', id: current.id })
      }
    }
  }
  const onPause = (event) => {
    if (current?.video !== event.target || current.resume || !working()) return
    if (current.key === keyOf(event.target)) current.position = event.target.currentTime
    // A player that is being taken away pauses too.
    const leaving = gone(event.target) || current.key !== keyOf(event.target)
    if (!leaving) {
      // The checks may not have seen the last seconds yet.
      current.played = Math.max(current.played, playedSoFar(event.target) - current.before)
      current.checked = current.position
    }
    report(leaving, !leaving)
  }
  const onLoad = (event) => {
    if (!(event.target instanceof HTMLVideoElement) || !working()) return
    if (current?.video === event.target && current.key === keyOf(event.target)) resume(event.target)
    else check()
  }

  // Media events don't bubble, but they can be caught on their way down.
  addEventListener('timeupdate', onTime, true)
  addEventListener('pause', onPause, true)
  addEventListener('loadedmetadata', onLoad, true)
  addEventListener('playing', onLoad, true)

  for (const name of ['pointerdown', 'keydown']) addEventListener(name, (event) => event.isTrusted && (touched = Date.now()), true)

  addEventListener('keeptrack-player', ({ relatedTarget: video }) => {
    if (!(video instanceof HTMLVideoElement) || video.isConnected || loose.has(video)) return
    loose.add(video)
    video.addEventListener('loadedmetadata', check, { once: true })
    check()
  })
  dispatchEvent(new Event('keeptrack-players'))

  const timer = setInterval(check, checkEvery * 1000)
  const leave = () => {
    if (current && !gone(current.video) && current.key === keyOf(current.video)) current.position = current.video.currentTime
    // The report can get lost while the page closes. The background script then saves what it was told last, so that has to be
    // just as new. A paused video is saved already, and something else may have been watched since.
    if (current && !current.resume && current.position !== current.reported) tell()
    report(true)
  }
  addEventListener('pagehide', () => {
    leave()
    // Browsers may keep this page for the back button. It must not report again when they drop it much later.
    line?.disconnect()
    line = null
  })
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'hidden') leave()
  })

  ext.runtime.onMessage.addListener((message, _sender, reply) => {
    if (message.type === 'read-page' && globalThis.keeptrackReadPage) reply(globalThis.keeptrackReadPage(message.rule))
  })

  /** Hands a link's start time to the frame with the player and tidies the address. */
  const takeMark = async () => {
    const found = window === top && mark.exec(location.href)
    if (!found) return
    const answer = await send({ type: 'resume-at', at: Number(found[1]), url: location.href })
    if (answer?.ok && mark.test(location.href)) history.replaceState(history.state, '', location.href.replace(mark, ''))
  }
  addEventListener('hashchange', () => void takeMark().then(check))
  void takeMark().then(check)
}

// Firefox hands the last value of an injected file back, and a function can not be copied.
undefined
