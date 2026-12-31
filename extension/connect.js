// Runs on KeepTrack's page in the tab that "Connect" opened. Takes the code for this browser from there once the person allows it.

if (!globalThis.keeptrackConnect) {
  globalThis.keeptrackConnect = true
  const ext = globalThis.browser ?? globalThis.chrome
  const tell = (message) => window.postMessage(message, location.origin)
  const ask = (message) => ext.runtime.sendMessage(message).catch(() => ({ ok: false, error: 'The extension did not answer. Choose “Connect” in it again.' }))
  addEventListener('message', async ({ source, origin, data }) => {
    if (source !== window || origin !== location.origin) return
    if (data?.keeptrack === 'page') tell({ keeptrack: 'extension' })
    if (data?.keeptrack === 'code') {
      const answer = await ask({ type: 'take-code', code: String(data.code) })
      tell({ keeptrack: 'answer', ok: Boolean(answer?.ok), error: answer?.error ?? '' })
    }
    if (data?.keeptrack === 'options') await ask({ type: 'open-options' })
  })
  // The page may be waiting already, or start to listen later and ask.
  tell({ keeptrack: 'extension' })
}

// Firefox hands the last value of an injected file back, and a promise can not be copied.
undefined
