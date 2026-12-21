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
    div { position: fixed; z-index: 2147483646; border: 3px solid #f4bf4f; border-radius: 4px; pointer-events: none; }`
  const note = document.createElement('p')
  note.textContent = `Click the ${field === 'title' ? 'name of the show' : field} on this page. Press Escape to stop.`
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
  const finish = (text) => {
    frame.hidden = true
    note.textContent = text
    removeEventListener('click', click, true)
    removeEventListener('pointermove', move, true)
    setTimeout(stop, 3500)
  }
  const swallow = (event) => {
    event.preventDefault()
    event.stopImmediatePropagation()
  }
  const move = (event) => {
    const element = document.elementFromPoint(event.clientX, event.clientY)
    if (!element) return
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
    swallow(event)
    const element = document.elementFromPoint(event.clientX, event.clientY)
    if (!element) return
    const text = element.textContent.replace(/\s+/g, ' ').trim().slice(0, 80)
    if (!text || (field !== 'title' && !/\d/.test(text))) {
      note.textContent = field === 'title' ? 'There is no text there. Click the name itself.' : `There is no number there. Click the ${field} number itself.`
      return
    }
    const answer = await ext.runtime.sendMessage({ type: 'picked', field, selector: selectorFor(element) })
    finish(answer?.ok ? `Got it: “${text}”. KeepTrack will look there on this site from now on.` : `That could not be saved. ${answer?.error ?? ''}`)
  }
  addEventListener('pointermove', move, true)
  addEventListener('keydown', key, true)
  for (const type of ['pointerdown', 'mousedown', 'pointerup', 'mouseup']) addEventListener(type, swallow, true)
  addEventListener('click', click, true)
}

// Firefox hands the last value of an injected file back, and a function can not be copied.
undefined
