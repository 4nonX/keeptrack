// Finds every text that KeepTrack shows and checks that each word list in extension/languages has all of them.
//
//   node scripts/languages.mjs            checks, and fails when something is missing or left over
//   node scripts/languages.mjs --tidy     drops what is no longer used and sorts the lists, then checks
//   node scripts/languages.mjs --missing  prints what each list lacks, ready to fill in
//
// Needs the packages of the web app: npm ci in frontend.
import { readdirSync, readFileSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { join } from 'node:path'

import { available } from '../extension/translate.js'

const root = join(import.meta.dirname, '..')
const ts = createRequire(join(root, 'frontend/package.json'))('typescript')
const folder = join(root, 'extension/languages')
const problems = []
const texts = new Set()

/** The texts that an expression can turn out as. */
function written(node, from) {
  if (ts.isStringLiteralLike(node)) texts.add(node.text)
  else if (ts.isConditionalExpression(node)) {
    written(node.whenTrue, from)
    written(node.whenFalse, from)
  } else if (ts.isParenthesizedExpression(node) || ts.isJsxExpression(node)) written(node.expression, from)
  else problems.push(`${from}: only texts that are written out can be translated, not ${node.getText()}`)
}

function readScript(path) {
  const source = ts.createSourceFile(path, readFileSync(join(root, path), 'utf8'), ts.ScriptTarget.Latest, true)
  const visit = (node) => {
    if (ts.isCallExpression(node) && ts.isIdentifier(node.expression) && node.expression.text === 't') written(node.arguments[0], path)
    if (ts.isJsxSelfClosingElement(node) && node.tagName.getText() === 'Words') {
      for (const attribute of node.attributes.properties) if (attribute.name?.getText() === 'text') written(attribute.initializer, path)
    }
    ts.forEachChild(node, visit)
  }
  visit(source)
}

const tidied = (text) => text.replace(/\s+/g, ' ').trim()

/** Texts in the extension's pages, put together as translatePage in language.js does. */
function readPage(path) {
  const page = readFileSync(join(root, path), 'utf8')
  texts.add(/<title>(.*?)<\/title>/.exec(page)[1])
  for (const [, tag, inner] of page.matchAll(/<(\w+)(?: [^>]*)? data-t>(.*?)<\/\1>/gs)) {
    let number = 0
    const text = tidied(inner.replace(/<(\w+)[^>]*>(.*?)<\/\1>/gs, (_, _tag, words) => `<${number}>${words}</${number++}>`))
    if (!text || /<[a-z]/.test(text)) problems.push(`${path}: can't read the text of a <${tag}>`)
    texts.add(text)
  }
  for (const [element, name] of page.matchAll(/<[^>]* data-t-for="([a-z-]+)"[^>]*>/g)) texts.add(new RegExp(` ${name}="([^"]*)"`).exec(element)[1])
  if ((page.match(/ data-t>/g) ?? []).length !== [...page.matchAll(/<(\w+)(?: [^>]*)? data-t>(.*?)<\/\1>/gs)].length) problems.push(`${path}: some elements with data-t were not read`)
}

/** The value of a Go expression that puts texts together, with {1}, {2} and so on for whatever is not written out. */
function goText(expression) {
  let number = 0
  let text = ''
  for (const [, quoted] of expression.matchAll(/"((?:[^"\\]|\\.)*)"|[^\s+"][^+"]*/g)) {
    text += quoted === undefined ? `{${++number}}` : JSON.parse(`"${quoted}"`).replace(/%[ds]/g, () => `{${++number}}`)
  }
  return text
}

/** What is inside the bracket that opens before this place, up to the one that closes it. */
function bracket(code, start) {
  let depth = 1
  for (const token of code.slice(start).matchAll(/"(?:[^"\\]|\\.)*"|[()]/g)) {
    depth += token[0] === '(' ? 1 : token[0] === ')' ? -1 : 0
    if (depth === 0) return code.slice(start, start + token.index)
  }
  return ''
}

/** Messages of the server that reach a page. Its log stays English. */
function readServer(path) {
  const code = readFileSync(join(root, path), 'utf8')
  for (const call of code.matchAll(/\b(?:InputError|UserError)\((?:fmt\.Sprintf\()?(?=")/g)) {
    const inner = bracket(code, call.index + call[0].length)
    // With Sprintf, the values after the text only fill its places.
    texts.add(goText(call[0].includes('Sprintf') ? /^"(?:[^"\\]|\\.)*"/.exec(inner)[0] : inner))
  }
  for (const [, inner] of code.matchAll(/\bwriteError\(w, [^"\n]*?("(?:[^"\\]|\\.)*")\)/g)) texts.add(goText(inner))
}

/** Reasons that end up inside such a message. */
function readReasons(path) {
  for (const [, inner] of readFileSync(join(root, path), 'utf8').matchAll(/\b(?:errors\.New|fmt\.Errorf)\(("(?:[^"\\]|\\.)*")/g)) if (!inner.includes('%w')) texts.add(goText(inner))
}

const filesIn = (path, ending) => readdirSync(join(root, path), { recursive: true }).filter((name) => ending.test(name) && !name.endsWith('_test.go')).map((name) => join(path, name))
filesIn('frontend/src', /\.tsx?$/).forEach(readScript)
filesIn('extension', /^(?!translate|language)[\w-]+\.js$/).forEach(readScript)
filesIn('extension', /\.html$/).forEach(readPage)
filesIn('internal', /\.go$/).filter((path) => !path.includes('fakes')).forEach(readServer)
readReasons('internal/fetch/fetch.go')
readReasons('internal/covers/covers.go')

const sorted = [...texts].sort((a, b) => a.localeCompare(b, 'en') || (a < b ? -1 : 1))
const countable = sorted.filter((text) => /\{(?:n|nth)\}/.test(text))
const marks = (text) => [...text.matchAll(/\{\w+\}|<\/?\d>/g)].map(([mark]) => mark).sort().join(' ')

/** The plural forms that whole numbers need in a language. */
function forms(locale, type) {
  const rules = new Intl.PluralRules(locale, { type })
  return new Set(['other', ...Array.from({ length: 200 }, (_, n) => rules.select(n))])
}

function check(name, words) {
  // English is its own word list, and only has to say how it counts.
  const wanted = name === 'en' ? countable : sorted
  const missing = wanted.filter((text) => !Object.hasOwn(words, text))
  for (const text of missing) problems.push(`${name}: missing ${JSON.stringify(text)}`)
  for (const [text, translation] of Object.entries(words)) {
    if (!texts.has(text)) problems.push(`${name}: not used any more ${JSON.stringify(text)}`)
    const all = typeof translation === 'string' ? { '': translation } : translation
    if (typeof translation !== 'string') {
      const type = text.includes('{nth}') ? 'ordinal' : 'cardinal'
      const needed = forms(name, type)
      const known = new Intl.PluralRules(name, { type }).resolvedOptions().pluralCategories
      for (const form of needed) if (!(form in translation)) problems.push(`${name}: no form "${form}" of ${JSON.stringify(text)}`)
      for (const form of Object.keys(translation)) if (!known.includes(form)) problems.push(`${name}: has no form "${form}", see ${JSON.stringify(text)}`)
    }
    for (const [form, one] of Object.entries(all)) {
      // A form for exactly one or two may say so in words.
      const same = marks(one) === marks(text) || (['zero', 'one', 'two'].includes(form) && marks(one) === marks(text.replace('{n}', '')))
      if (!one || !same) problems.push(`${name}: other marks than in English, ${JSON.stringify(text)} is ${JSON.stringify(one)}`)
    }
  }
  return missing
}

const lists = readdirSync(folder).filter((file) => file.endsWith('.json')).map((file) => file.slice(0, -5))
if ([...lists].sort().join() !== [...available].sort().join()) problems.push(`translate.js names ${available.join(', ')}, but the word lists are ${lists.join(', ')}`)
for (const name of lists) {
  const path = join(folder, `${name}.json`)
  let words = JSON.parse(readFileSync(path, 'utf8'))
  if (process.argv.includes('--tidy')) {
    words = Object.fromEntries(sorted.filter((text) => Object.hasOwn(words, text)).map((text) => [text, words[text]]))
    writeFileSync(path, `${JSON.stringify(words, null, 2)}\n`)
  }
  const missing = check(name, words)
  if (process.argv.includes('--missing') && missing.length > 0) console.log(name, JSON.stringify(Object.fromEntries(missing.map((text) => [text, ''])), null, 2))
}

if (problems.length > 0) {
  console.error(problems.join('\n'))
  console.error(`${problems.length} problems with the languages. CONTRIBUTING.md says how to solve them.`)
  process.exit(1)
}
console.log(`${texts.size} texts in ${lists.length} languages`)
