// Runs before the page's own scripts, because some sites tidy their address and lose the start time in a link from KeepTrack.

{
  const found = /[#?&]keeptrack-t=(\d+)$/.exec(location.href)
  if (found) void (globalThis.browser ?? globalThis.chrome).runtime.sendMessage({ type: 'resume-at', at: Number(found[1]), url: location.href }).catch(() => undefined)
}

// Firefox hands the last value of an injected file back, and a promise can not be copied.
undefined
