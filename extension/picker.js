// Lets the person point at the title, season or episode on a page.

globalThis.keeptrackPick = (field) => {
  document.querySelector('keeptrack-picker')?.remove()
  const ext = globalThis.browser ?? globalThis.chrome
  const host = document.createElement('keeptrack-picker')
  const root = host.attachShadow({ mode: 'closed' })
  const style = document.createElement('style')
  style.textContent = `
    :host { all: initial; }
    p { position: fixed; z-index: 2147483647; inset: 16px auto auto 50%; transform: translateX(-50%); margin: 0; padding: 12px 18px;
      font: 600 16px/1.4 system-ui, sans-serif; color: #1c1503; background: #f4bf4f; border-radius: 10px; pointer-events: none; max-width: 80vw; }
    @media (pointer: coarse) { p { inset: auto auto 24px 50%; width: max-content; } }
    button { pointer-events: auto; display: block; margin: 8px 0 0; padding: 8px 14px; font: inherit; color: inherit; background: none; border: 2px solid; border-radius: 8px; }
    div { position: fixed; z-index: 2147483646; border: 3px solid #f4bf4f; border-radius: 4px; pointer-events: none; }`
  const note = document.createElement('p')
  const text = document.createElement('span')
  const say = (message) => (text.textContent = message)
  // Phones have no pointer to hover with and no Escape key.
  const press = matchMedia('(pointer: coarse)').matches ? 'Tap' : 'Click'
  say(`${press} the ${field === 'title' ? 'name of the show' : field} on this page.`)
  const cancel = document.createElement('button')
  cancel.type = 'button'
  cancel.textContent = 'Stop'
  note.append(text, cancel)
  const frame = document.createElement('div')
  frame.hidden = true
  root.append(style, note, frame)
  document.documentElement.append(host)

  const stateClass = /^(?:active|current|selected|playing|is-active|on)$/i
  const stable = (name) => /^[a-z][a-z_-]*$/i.test(name) && name.length < 40
  const describe = (element) => {
    if (element.id && stable(element.id)) return `#${CSS.escape(element.id)}`
    const names = [...element.classList].filter((name) => stable(name) || stateClass.test(name)).slice(0, 4)
    return element.localName + names.map((name) => `.${CSS.escape(name)}`).join('')
  }
  /** The shortest path that finds this element without counting its position in a list. */
  const selectorFor = (element) => {
    let path = ''
    for (let node = element; node && node !== document.documentElement; node = node.parentElement) {
      path = path ? `${describe(node)} > ${path}` : describe(node)
      if (document.querySelector(path) === element) return path
    }
    const steps = []
    for (let node = element; node.parentElement; node = node.parentElement) {
      const twins = [...node.parentElement.children].filter((child) => child.localName === node.localName)
      steps.unshift(`${node.localName}:nth-of-type(${twins.indexOf(node) + 1})`)
    }
    return steps.join(' > ')
  }

  const stop = () => {
    removeEventListener('pointermove', move, true)
    removeEventListener('keydown', key, true)
    for (const type of ['pointerdown', 'mousedown', 'pointerup', 'mouseup']) removeEventListener(type, swallow, true)
    removeEventListener('click', click, true)
    host.remove()
  }
  const finish = (message) => {
    frame.hidden = true
    say(message)
    removeEventListener('click', click, true)
    removeEventListener('pointermove', move, true)
    setTimeout(stop, 3500)
  }
  const own = (event) => event.target === host
  const swallow = (event) => {
    if (own(event)) return
    event.preventDefault()
    event.stopImmediatePropagation()
  }
  const move = (event) => {
    const element = document.elementFromPoint(event.clientX, event.clientY)
    if (!element || element === host) return
    const box = element.getBoundingClientRect()
    frame.hidden = false
    Object.assign(frame.style, { left: `${box.left - 3}px`, top: `${box.top - 3}px`, width: `${box.width}px`, height: `${box.height}px` })
  }
  const key = (event) => {
    if (event.key !== 'Escape') return
    swallow(event)
    stop()
  }
  const click = async (event) => {
    if (own(event)) return
    swallow(event)
    const element = document.elementFromPoint(event.clientX, event.clientY)
    if (!element) return
    const found = element.textContent.replace(/\s+/g, ' ').trim().slice(0, 80)
    if (!found || (field !== 'title' && !/\d/.test(found))) {
      say(field === 'title' ? `There is no text there. ${press} the name itself.` : `There is no number there. ${press} the ${field} number itself.`)
      return
    }
    const answer = await ext.runtime.sendMessage({ type: 'picked', field, selector: selectorFor(element) })
    finish(answer?.ok ? `Got it: “${found}”. KeepTrack will look there on this site from now on.` : `That could not be saved. ${answer?.error ?? ''}`)
  }
  cancel.addEventListener('click', stop)
  addEventListener('pointermove', move, true)
  addEventListener('keydown', key, true)
  for (const type of ['pointerdown', 'mousedown', 'pointerup', 'mouseup']) addEventListener(type, swallow, true)
  addEventListener('click', click, true)
}

// Firefox hands the last value of an injected file back, and a function can not be copied.
undefined
