// Puts a file from KeepTrack into the import form of the page. The person checks and confirms it there.

globalThis.keeptrackHandOver = (file) => {
  if (globalThis.keeptrackHandingOver) return
  globalThis.keeptrackHandingOver = true
  const ext = globalThis.browser ?? globalThis.chrome

  const note = document.createElement('div')
  note.setAttribute('role', 'status')
  note.style.cssText =
    'position:fixed;z-index:2147483647;right:16px;bottom:16px;max-width:320px;padding:12px 16px;border-radius:10px;background:#10201f;color:#fff;font:15px/1.4 system-ui,sans-serif;box-shadow:0 4px 20px rgb(0 0 0/.4)'
  const text = document.createElement('p')
  text.style.cssText = 'margin:0 0 8px;color:inherit;font:inherit'
  const close = document.createElement('button')
  close.type = 'button'
  close.textContent = 'Close'
  close.style.cssText = 'padding:4px 10px;border:1px solid #fff;border-radius:6px;background:none;color:#fff;font:inherit;cursor:pointer'
  note.append(text, close)
  const say = (message) => {
    text.textContent = message
    if (!note.isConnected) document.body.append(note)
  }

  const form = () => {
    const fields = [...document.querySelectorAll('input[type=file]')].filter((field) => !field.disabled && !/image|video|audio/.test(field.accept))
    return fields.find((field) => /csv/i.test(field.accept)) ?? fields[0]
  }

  const stop = () => {
    clearInterval(timer)
    globalThis.keeptrackHandingOver = false
  }
  const what = file.titles === 1 ? '1 title' : `${file.titles} titles`
  const look = () => {
    const field = form()
    if (!field) {
      if (location.pathname === new URL(file.url).pathname || Date.now() - started > 3000) {
        say(`KeepTrack has ${what} ready. It adds the file as soon as this page shows its import form. Sign in or open “Import” here if you have to.`)
      }
      return
    }
    // The page is not marked as done with, so that it gets the file only once.
    clearInterval(timer)
    const data = new DataTransfer()
    data.items.add(new File([file.csv], file.name, { type: 'text/csv' }))
    field.files = data.files
    if (field.files.length !== 1) {
      say('This browser does not let KeepTrack fill in the form. Download the file from Connected services in KeepTrack instead.')
      return
    }
    say(`KeepTrack put ${what} into this form. Check the list and confirm the import here.`)
    // The page may move on at once, so KeepTrack hears about it first.
    const go = () => {
      field.dispatchEvent(new Event('input', { bubbles: true }))
      field.dispatchEvent(new Event('change', { bubbles: true }))
    }
    ext.runtime.sendMessage({ type: 'handed-over' }).then(go, go)
  }
  const started = Date.now()
  const timer = setInterval(look, 500)
  close.addEventListener('click', () => {
    note.remove()
    stop()
  })
  look()
}

// Firefox hands the last value of an injected file back, and a function can not be copied.
undefined
