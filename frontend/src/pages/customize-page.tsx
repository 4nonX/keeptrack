import { ArrowDown, ArrowUp } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link } from 'react-router'

import { GroupSettings } from '../components/group-settings'
import { Entries } from '../components/poster'
import { useItems, useTitle } from '../hooks'
import { defaultLook, sectionNames, useLook } from '../look'
import { sorts } from '../sorts'
import type { Look } from '../types'

type Choice = Exclude<keyof Look, 'home' | 'groups' | 'accent' | 'css'>

const palettes = { sea: 'Sea', slate: 'Slate', black: 'Black', moss: 'Moss', plum: 'Plum', rust: 'Rust' }

export function CustomizePage() {
  useTitle('Customize')
  const { look, change, own, setOwn } = useLook()
  const items = useItems()
  useEffect(() => {
    document.getElementById(location.hash.slice(1))?.scrollIntoView()
  }, [])
  const sample = (items.data ?? []).filter((i) => i.cover).slice(0, 8)
  return (
    <div className="narrow">
      <h1>Customize</h1>
      <p className="muted">Changes show at once and are saved for you.</p>
      <label className="check">
        <input type="checkbox" checked={own} onChange={(e) => setOwn(e.target.checked)} />
        <span>
          Keep a separate look on this device
          <span className="muted"> {own ? 'Turning this off brings back the shared look.' : 'Right now all your devices share one look.'}</span>
        </span>
      </label>

      <section>
        <h2>Colors</h2>
        <Choices name="mode" title="Brightness" options={{ auto: 'Like the device', light: 'Light', dark: 'Dark' }} />
        <Choices name="palette" title="Palette" options={palettes} swatches />
        <div>
          <strong id="accent-label">Accent color</strong>
          <div className="color-field">
            <input type="color" aria-labelledby="accent-label" value={look.accent || '#2f9e8f'} onChange={(e) => change({ accent: e.target.value.toLowerCase() })} />
            <button type="button" className="button" disabled={!look.accent} onClick={() => change({ accent: '' })}>
              Use the palette’s color
            </button>
          </div>
          <p className="muted">Very light or dark picks are adjusted so that text stays readable.</p>
        </div>
      </section>

      <section>
        <h2>Text and shapes</h2>
        <Choices name="font" title="Font" options={{ archivo: 'Archivo', system: 'System', serif: 'Serif', mono: 'Monospace' }} />
        <Choices name="text" title="Text size" options={{ small: 'Small', normal: 'Normal', large: 'Large', larger: 'Larger' }} />
        <Choices name="corners" title="Corners" options={{ square: 'Square', soft: 'Soft', round: 'Round' }} />
      </section>

      <section>
        <h2>Library</h2>
        <Choices name="view" title="Show titles as" options={{ covers: 'Covers', list: 'List' }} />
        <Choices name="covers" title="Cover size" options={{ small: 'Small', normal: 'Normal', large: 'Large' }} />
        {look.view === 'covers' && <Choices name="captions" title="Under each cover" options={{ full: 'Title and status', title: 'Title only', none: 'Nothing' }} />}
        <label className="stack">
          <strong>Sort the library by</strong>
          <select value={look.sort} onChange={(e) => change({ sort: e.target.value })}>
            {Object.entries(sorts).map(([key, s]) => (
              <option key={key} value={key}>
                {s.name}
              </option>
            ))}
          </select>
        </label>
        {sample.length > 0 && (
          <div className="preview" aria-label="Preview" role="group" inert>
            <Entries items={sample} />
          </div>
        )}
      </section>

      <GroupSettings />
      <HomeSections />
      <OwnCss key={own ? 'here' : 'shared'} />

      <section>
        <h2>Start over</h2>
        <button type="button" className="button" onClick={() => change({ ...defaultLook, css: look.css })}>
          Reset everything except your CSS
        </button>
      </section>
    </div>
  )
}

function Choices({ name, title, options, swatches = false }: { name: Choice; title: string; options: Record<string, string>; swatches?: boolean }) {
  const { look, change } = useLook()
  return (
    <fieldset className="choices">
      <legend>{title}</legend>
      <div>
        {Object.entries(options).map(([value, label]) => (
          <label key={value} className="choice">
            <input type="radio" name={name} value={value} checked={look[name] === value} onChange={() => change({ [name]: value })} />
            {swatches && <span className="swatch" data-palette={value} aria-hidden />}
            {label}
          </label>
        ))}
      </div>
    </fieldset>
  )
}

function HomeSections() {
  const { look, change } = useLook()
  const { home } = look
  const hidden = Object.keys(sectionNames).filter((s) => !home.includes(s))
  const move = (from: number, by: number) => {
    const next = [...home]
    const [section] = next.splice(from, 1)
    if (section) next.splice(from + by, 0, section)
    change({ home: next })
  }
  return (
    <section>
      <h2>Watch page</h2>
      <p>
        Choose what the <Link to="/">Watch page</Link> shows, and in which order. Sections without titles stay hidden.
      </p>
      <ul className="order">
        {[...home, ...hidden].map((section, index) => {
          const shown = index < home.length
          const name = sectionNames[section]
          return (
            <li key={section} className={shown ? '' : 'muted'}>
              <label>
                <input type="checkbox" checked={shown} onChange={() => change({ home: shown ? home.filter((s) => s !== section) : [...home, section] })} />
                {name}
              </label>
              {shown && (
                <>
                  <button type="button" className="icon-button" aria-label={`Move ${name} up`} disabled={index === 0} onClick={() => move(index, -1)}>
                    <ArrowUp aria-hidden />
                  </button>
                  <button type="button" className="icon-button" aria-label={`Move ${name} down`} disabled={index === home.length - 1} onClick={() => move(index, 1)}>
                    <ArrowDown aria-hidden />
                  </button>
                </>
              )}
            </li>
          )
        })}
      </ul>
    </section>
  )
}

function OwnCss() {
  const { look, change } = useLook()
  const [text, setText] = useState(look.css)
  const [known, setKnown] = useState(look.css)
  // Another device changed it. Text that is being written here stays.
  if (look.css !== known) {
    setKnown(look.css)
    if (text === known) setText(look.css)
  }
  return (
    <section>
      <h2>Your own CSS</h2>
      <p>
        For everything else. It can use the variables <code>--bg</code>, <code>--surface</code>, <code>--raised</code>, <code>--line</code>, <code>--text</code>, <code>--muted</code>,{' '}
        <code>--accent</code>, <code>--seen</code> and <code>--poster</code>.
      </p>
      <textarea className="css-field" aria-label="Your own CSS" rows={8} maxLength={50000} spellCheck={false} placeholder=":root { --bg: midnightblue }" value={text} onChange={(e) => setText(e.target.value)} />
      <button type="button" className="button" disabled={text === look.css} onClick={() => change({ css: text })}>
        Apply CSS
      </button>
      <p className="muted">
        If it ever hides something you need, open <code>{location.origin}/customize?plain</code>, which leaves it out.
      </p>
    </section>
  )
}
