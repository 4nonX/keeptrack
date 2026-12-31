// Shows the extension in the language of the browser.
import { isRightToLeft, pickLanguage, pieces, speaker } from './translate.js'

const { list, locale } = pickLanguage(navigator.languages)
let words = speaker({}, locale)

/** Done once the words are there. Until then everything is English. */
export const languageReady = fetch((globalThis.browser ?? globalThis.chrome).runtime.getURL(`languages/${list || 'en'}.json`))
  .then((response) => response.json())
  .then(
    (found) => void (words = speaker(found, locale)),
    (error) => console.warn('KeepTrack: the words of this language could not be loaded', error),
  )

export const t = (text, values) => words.t(text, values)
/** Translates a message from the server. */
export const said = (message) => words.said(message)

const wordingOf = (element) => {
  let number = 0
  return [...element.childNodes]
    .map((node) => (node.nodeType === Node.TEXT_NODE ? node.data : `<${number}>${node.textContent}</${number++}>`))
    .join('')
    .replace(/\s+/g, ' ')
    .trim()
}

/** Translates a page of the extension: whatever is inside elements marked with data-t, and the attributes that data-t-for names. */
export async function translatePage() {
  await languageReady
  document.documentElement.lang = list || 'en'
  document.documentElement.dir = isRightToLeft(locale) ? 'rtl' : 'ltr'
  document.title = t(document.title)
  for (const element of document.querySelectorAll('[data-t]')) {
    const inner = [...element.children]
    element.replaceChildren(
      ...pieces(words.wording(wordingOf(element))).map(([text, number]) => {
        const child = inner[number]
        if (!child) return text
        child.textContent = text
        return child
      }),
    )
  }
  for (const element of document.querySelectorAll('[data-t-for]')) {
    const name = element.dataset.tFor
    element.setAttribute(name, t(element.getAttribute(name)))
  }
}
