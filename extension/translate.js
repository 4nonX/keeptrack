// Picks the language of the browser and finds the words for it. The web app and the extension share this file and the word lists.
// A text is looked up by its English wording, so whatever has no translation is shown in English.

/** The word lists in the folder "languages". */
export const available = ['ar', 'de', 'en', 'es', 'fr', 'it', 'ja', 'ko', 'nl', 'pl', 'pt', 'ru', 'tr', 'zh-Hans', 'zh-Hant']

const written = (tag) => {
  try {
    return new Intl.Locale(tag).maximize()
  } catch {
    return null // not a language
  }
}
// Browsers ask for Norwegian under three names, and still for some languages under an old one.
const sameAs = { no: 'nb', nn: 'nb', iw: 'he', in: 'id', tl: 'fil' }

/** The word list for one language that the person asked for, or an empty text. */
function listFor(tag, lists) {
  const asked = written(tag)
  if (!asked) return ''
  const language = sameAs[asked.language] ?? asked.language
  // Portuguese differs between Brazil and everywhere else.
  const region = language === 'pt' && asked.region !== 'BR' ? 'PT' : asked.region
  const list = [`${language}-${asked.script}`, `${language}-${region}`, language].find((name) => lists.includes(name)) ?? ''
  // A list in another script would not be of use, such as Cyrillic to somebody who reads Serbian in Latin letters.
  return list && written(list).script === asked.script ? list : ''
}

/** Goes through the languages in the order the person likes them: { list, locale }. The list is empty when none of them is translated. */
export function pickLanguage(wanted, lists = available) {
  for (const tag of wanted) {
    const list = listFor(tag, lists)
    if (list) return { list, locale: numbered(tag) }
  }
  return { list: '', locale: numbered('en-GB') }
}

// Episode numbers are written with 0 to 9 everywhere, so dates are too.
const numbered = (tag) => new Intl.Locale(tag, { numberingSystem: 'latn' }).toString()

export const isRightToLeft = (locale) => /^(?:Arab|Hebr|Thaa|Syrc|Nkoo|Adlm|Rohg)$/.test(written(locale)?.script ?? '')

const fill = (text, values) => text.replace(/\{(\w+)\}/g, (whole, name) => (name in values ? String(values[name]) : whole))
const escaped = (text) => text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

/** What a page needs to speak the language of a word list. */
export function speaker(words, locale) {
  const plural = new Intl.PluralRules(locale)
  const ordinal = new Intl.PluralRules(locale, { type: 'ordinal' })

  /** The wording for these values, with the places for them still open. The value `n` decides on the plural, `nth` on forms such as 1st and 2nd. */
  const wording = (text, values = {}) => {
    const found = Object.hasOwn(words, text) ? words[text] : text
    if (typeof found === 'string') return found
    return found['nth' in values ? ordinal.select(values.nth) : plural.select(values.n ?? 0)] ?? found.other
  }
  const t = (text, values = {}) => fill(wording(text, values), values)

  let patterns
  /** Translates a message that the server wrote. Its texts have numbers where it puts something in. */
  const said = (message) => {
    if (Object.hasOwn(words, message)) return t(message)
    patterns ??= Object.keys(words)
      .filter((text) => /\{\d\}/.test(text))
      .map((text) => ({ text, pattern: new RegExp(`^${text.split(/\{\d\}/).map(escaped).join('(.+)')}$`, 's') }))
    for (const { text, pattern } of patterns) {
      const parts = pattern.exec(message)
      if (parts) return t(text, Object.fromEntries(parts.slice(1).map((part, index) => [index + 1, said(part)])))
    }
    return message
  }
  return { t, wording, said, fill }
}

/** Cuts a wording such as "Open <0>Settings</0>." into plain parts and those that belong into an element: [text, number]. */
export const pieces = (wording) =>
  wording
    .split(/(<(\d)>.*?<\/\2>)/s)
    .filter((_, index) => index % 3 !== 2)
    .map((part) => {
      const inside = /^<(\d)>(.*)<\/\1>$/s.exec(part)
      return inside ? [inside[2], Number(inside[1])] : [part, -1]
    })
    .filter(([text, number]) => text || number >= 0)
