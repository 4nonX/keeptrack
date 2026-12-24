// Runs among the page's own scripts, before them. Some sites play a video that is never put into the page,
// so a search can't find it. This notices when such a video is loaded or played, and shows it to the watcher.

{
  const done = Symbol.for('keeptrack-hook')
  if (!(done in globalThis)) {
    Object.defineProperty(globalThis, done, { value: true })
    const { MouseEvent, HTMLVideoElement, Reflect, WeakRef } = globalThis
    const tellWatcher = globalThis.dispatchEvent.bind(globalThis)
    let known = []

    // An event is the only thing that can hand an element from the page to an extension.
    const show = (video) => tellWatcher(new MouseEvent('keeptrack-player', { relatedTarget: video }))
    const meet = (media) => {
      if (!(media instanceof HTMLVideoElement) || media.isConnected) return
      known = known.filter((ref) => ref.deref())
      if (!known.some((ref) => ref.deref() === media)) known.push(new WeakRef(media))
      show(media)
    }
    for (const name of ['load', 'play']) {
      const usual = Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype, name)
      const value = new Proxy(usual.value, {
        apply(method, media, args) {
          try {
            meet(media)
          } catch {
            // Whatever happens here, the video has to play.
          }
          return Reflect.apply(method, media, args)
        },
      })
      Object.defineProperty(HTMLMediaElement.prototype, name, { ...usual, value })
    }
    // The watcher starts later than this and asks for what it missed.
    addEventListener('keeptrack-players', () => known.forEach((ref) => ref.deref() && show(ref.deref())))
  }
}

// Firefox hands the last value of an injected file back, and a function can not be copied.
undefined
