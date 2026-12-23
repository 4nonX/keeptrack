// Watches videos on followed sites. Runs in every frame, because players are often embedded.

if (!globalThis.keeptrackWatching) {
  globalThis.keeptrackWatching = true
  const ext = globalThis.browser ?? globalThis.chrome
  const checkEvery = 5
  const reportEvery = 10
  const settleTime = 30 // seconds of real playback before anything is reported
  const earliest = 30 // a video paused before this second has nothing to resume
  const shortest = 120 // shorter videos are adverts and trailers
  const mark = /[#?&]keeptrack-t=(\d+)$/ // what the server adds to links that continue a video

  let current = null

  const send = (message) =>
    ext.runtime.sendMessage(message).catch(() => {
      // The extension was updated or removed. This copy has nothing left to talk to.
      clearInterval(timer)
    })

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
    void send({ type: 'playing', id: current.id, at: Date.now(), leaving, position: Math.floor(current.position), duration: Math.floor(current.duration) })
  }

  const keyOf = (video) => `${video.currentSrc}|${Math.round(video.duration)}|${location.pathname}${location.search}`

  /** Moves the player to where a link from KeepTrack points. Players may jump back while they load, so this insists for a while. */
  const resume = (video) => {
    if (!current?.resume || current.video !== video) return
    const { at } = current.resume
    if (Math.abs(video.currentTime - at) <= 3) return
    if (current.resume.tries >= 5) {
      current.resume = null
      return
    }
    current.resume.tries += 1
    video.currentTime = at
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
      position: video.currentTime,
      checked: video.currentTime,
      duration: video.duration,
      before,
      played: playedSoFar(video) - before,
      sinceReport: 0,
      reported: -1,
      noted: false,
      resume: null,
    }
    // Media events inside a web component don't reach the window.
    if (video.getRootNode() !== document) {
      video.addEventListener('timeupdate', onTime)
      video.addEventListener('pause', onPause)
      video.addEventListener('loadedmetadata', onLoad)
      video.addEventListener('playing', onLoad)
    }
    const started = current
    void send({ type: 'resume-point' }).then((answer) => {
      if (current !== started || !(answer?.at > 0) || answer.at >= video.duration) return
      started.resume = { at: answer.at, tries: 0 }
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
    showPlayers()
    const video = globalThis
      .keeptrackFind('video')
      .filter((v) => Number.isFinite(v.duration) && v.duration >= shortest && v.readyState > 0)
      .sort((a, b) => Number(a.paused) - Number(b.paused) || b.duration - a.duration)[0]
    if (!video) return
    const key = keyOf(video)
    if (current?.key !== key || current.video !== video) {
      report(true)
      begin(video, key)
      return
    }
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
    if (current?.video !== video) return
    if (current.key !== keyOf(video)) {
      check()
      return
    }
    current.position = video.currentTime
    if (!current.resume) tell()
    if (current.resume && !video.paused && video.currentTime > current.resume.at + 1 && video.currentTime < current.resume.at + 30) {
      // It really continued there, so the position counts from now on.
      current.resume = null
      current.played = Math.max(current.played, settleTime)
      if (!current.noted) {
        current.noted = true
        void send({ type: 'started', id: current.id })
      }
      void send({ type: 'resumed' })
    }
  }
  const onPause = (event) => {
    if (current?.video !== event.target || current.resume) return
    if (current.key === keyOf(event.target)) current.position = event.target.currentTime
    // A player that is being taken away pauses too.
    const leaving = !event.target.isConnected || current.key !== keyOf(event.target)
    if (!leaving) {
      // The checks may not have seen the last seconds yet.
      current.played = Math.max(current.played, playedSoFar(event.target) - current.before)
      current.checked = current.position
    }
    report(leaving, !leaving)
  }
  const onLoad = (event) => {
    if (!(event.target instanceof HTMLVideoElement)) return
    if (current?.video === event.target && current.key === keyOf(event.target)) resume(event.target)
    else check()
  }

  // Media events don't bubble, but they can be caught on their way down.
  addEventListener('timeupdate', onTime, true)
  addEventListener('pause', onPause, true)
  addEventListener('loadedmetadata', onLoad, true)
  addEventListener('playing', onLoad, true)

  const timer = setInterval(check, checkEvery * 1000)
  const leave = () => {
    if (current && current.video.isConnected && current.key === keyOf(current.video)) current.position = current.video.currentTime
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
