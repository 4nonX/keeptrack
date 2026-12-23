// Runs on KeepTrack's own pages. Links that continue a video go through the extension, which knows whether this browser can jump there.

if (!globalThis.keeptrackLinks) {
  globalThis.keeptrackLinks = true
  const ext = globalThis.browser ?? globalThis.chrome
  addEventListener(
    'click',
    (event) => {
      const link = event.target instanceof Element ? event.target.closest('a[href]') : null
      if (!link || !/[#?&]keeptrack-t=\d+$/.test(link.href)) return
      if (!event.isTrusted || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
      if (!ext.runtime?.id) return // the extension was updated or removed, so the link works as usual
      event.preventDefault()
      ext.runtime.sendMessage({ type: 'open-link', url: link.href }).then(
        (answer) => answer?.ok || location.assign(link.href),
        () => location.assign(link.href),
      )
    },
    true,
  )
}
