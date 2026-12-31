import { ArrowDown, ArrowUp } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link } from 'react-router'

import { GroupSettings } from '../components/group-settings'
import { Entries } from '../components/poster'
import { Words } from '../components/words'
import { useItems, useTitle } from '../hooks'
import { t } from '../language'
import { defaultLook, sectionNames, useLook } from '../look'
import { sorts } from '../sorts'
import type { Look } from '../types'

type Choice = Exclude<keyof Look, 'home' | 'groups' | 'accent' | 'css'>

const palettes = { sea: t('Sea'), slate: t('Slate'), black: t('Black'), moss: t('Moss'), plum: t('Plum'), rust: t('Rust') }

export function CustomizePage() {
  useTitle(t('Customize'))
  const { look, change, own, setOwn } = useLook()
  const items = useItems()
  useEffect(() => {
    document.getElementById(location.hash.slice(1))?.scrollIntoView()
  }, [])
  const sample = (items.data ?? []).filter((i) => i.cover).slice(0, 8)
  return (
    <div className="narrow">
      <h1>{t('Customize')}</h1>
      <p className="muted">{t('Changes show at once and are saved for you.')}</p>
      <label className="check">
        <input type="checkbox" checked={own} onChange={(e) => setOwn(e.target.checked)} />
        <span>
          {t('Keep a separate look on this device')}
          <span className="muted"> {own ? t('Turning this off brings back the shared look.') : t('Right now all your devices share one look.')}</span>
        </span>
      </label>

      <section>
        <h2>{t('Colors')}</h2>
        <Choices name="mode" title={t('Brightness')} options={{ auto: t('Like the device'), light: t('Light'), dark: t('Dark') }} />
        <Choices name="palette" title={t('Palette')} options={palettes} swatches />
        <div>
          <strong id="accent-label">{t('Accent color')}</strong>
          <div className="color-field">
            <input type="color" aria-labelledby="accent-label" value={look.accent || '#2f9e8f'} onChange={(e) => change({ accent: e.target.value.toLowerCase() })} />
            <button type="button" className="button" disabled={!look.accent} onClick={() => change({ accent: '' })}>
              {t('Use the palette’s color')}
            </button>
          </div>
          <p className="muted">{t('Very light or dark picks are adjusted so that text stays readable.')}</p>
        </div>
      </section>

      <section>
        <h2>{t('Text and shapes')}</h2>
        <Choices name="font" title={t('Font')} options={{ archivo: 'Archivo', system: t('System'), serif: t('Serif'), mono: t('Monospace') }} />
        <Choices name="text" title={t('Text size')} options={{ small: t('Small'), normal: t('Normal'), large: t('Large'), larger: t('Larger') }} />
        <Choices name="corners" title={t('Corners')} options={{ square: t('Square'), soft: t('Soft'), round: t('Round') }} />
      </section>

      <section>
        <h2>{t('Library')}</h2>
        <Choices name="view" title={t('Show titles as')} options={{ covers: t('Covers'), list: t('List') }} />
        <Choices name="covers" title={t('Cover size')} options={{ small: t('Small'), normal: t('Normal'), large: t('Large') }} />
        {look.view === 'covers' && <Choices name="captions" title={t('Under each cover')} options={{ full: t('Title and status'), title: t('Title only'), none: t('Nothing') }} />}
        <label className="stack">
          <strong>{t('Sort the library by')}</strong>
          <select value={look.sort} onChange={(e) => change({ sort: e.target.value })}>
            {Object.entries(sorts).map(([key, s]) => (
              <option key={key} value={key}>
                {s.name}
              </option>
            ))}
          </select>
        </label>
        {sample.length > 0 && (
          <div className="preview" aria-label={t('Preview')} role="group" inert>
            <Entries items={sample} />
          </div>
        )}
      </section>

      <GroupSettings />
      <HomeSections />
      <OwnCss key={own ? 'here' : 'shared'} />

      <section>
        <h2>{t('Start over')}</h2>
        <button type="button" className="button" onClick={() => change({ ...defaultLook, css: look.css })}>
          {t('Reset everything except your CSS')}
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
      <h2>{t('Watch page')}</h2>
      <p>
        <Words text="Choose what the <0>Watch page</0> shows, and in which order. Sections without titles stay hidden." tags={[<Link to="/" />]} />
      </p>
      <ul className="order">
        {[...home, ...hidden].map((section, index) => {
          const shown = index < home.length
          const name = sectionNames[section] ?? section
          return (
            <li key={section} className={shown ? '' : 'muted'}>
              <label>
                <input type="checkbox" checked={shown} onChange={() => change({ home: shown ? home.filter((s) => s !== section) : [...home, section] })} />
                {name}
              </label>
              {shown && (
                <>
                  <button type="button" className="icon-button" aria-label={t('Move {name} up', { name })} disabled={index === 0} onClick={() => move(index, -1)}>
                    <ArrowUp aria-hidden />
                  </button>
                  <button type="button" className="icon-button" aria-label={t('Move {name} down', { name })} disabled={index === home.length - 1} onClick={() => move(index, 1)}>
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
      <h2>{t('Your own CSS')}</h2>
      <p>
        {t('For everything else. It can use these variables:')} <code>--bg</code>, <code>--surface</code>, <code>--raised</code>, <code>--line</code>, <code>--text</code>, <code>--muted</code>,{' '}
        <code>--accent</code>, <code>--seen</code>, <code>--poster</code>
      </p>
      <textarea className="css-field" aria-label={t('Your own CSS')} rows={8} maxLength={50000} spellCheck={false} placeholder=":root { --bg: midnightblue }" value={text} onChange={(e) => setText(e.target.value)} />
      <button type="button" className="button" disabled={text === look.css} onClick={() => change({ css: text })}>
        {t('Apply CSS')}
      </button>
      <p className="muted">
        <Words text="If it ever hides something you need, open <0>{address}</0>, which leaves it out." tags={[<code />]} values={{ address: `${location.origin}/customize?plain` }} />
      </p>
    </section>
  )
}
