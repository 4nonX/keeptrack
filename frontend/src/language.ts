import { available, isRightToLeft, pickLanguage, speaker, type Values, type Words } from '../../extension/translate.js'
import { standTranslation } from './browser-translation'

const lists = import.meta.glob<Words>('../../extension/languages/*.json', { import: 'default' })

const { list, locale } = pickLanguage(navigator.languages, available)

async function load(): Promise<Words> {
  try {
    return (await lists[`../../extension/languages/${list || 'en'}.json`]?.()) ?? {}
  } catch {
    return {} // the page works in English, too
  }
}
// Every other file waits here until the words are loaded, so they can be used anywhere.
const words = speaker(await load(), locale)

/** The language of the browser, for dates and sorting. */
export { locale }
export const { wording, fill } = words

/** A text in the language of the browser. The value `n` decides on the plural, `nth` on forms such as 1st and 2nd. */
export const t = (text: string, values?: Values): string => words.t(text, values)

/** Translates a message from the server. */
export const said = (message: string): string => words.said(message)

/** For a name in the middle of a sentence. German writes its nouns with a capital there, too. */
export const inSentence = (name: string) => (/^(?:de|lb)\b/.test(locale) ? name : name.toLocaleLowerCase(locale))

const and = new Intl.ListFormat(locale, { type: 'conjunction' })
export const listed = (names: string[]) => and.format(names)

const root = document.documentElement
root.lang = list || 'en'
root.dir = isRightToLeft(locale) ? 'rtl' : 'ltr'
addEventListener('languagechange', () => location.reload())

// Without a word list the page stays English, and the browser can offer its own translation.
if (!list) standTranslation()
