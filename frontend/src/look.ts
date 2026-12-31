import { createContext, useContext } from 'react'

import { usualGroups } from './groups'
import { t } from './language'
import type { Look } from './types'

export const defaultLook: Look = {
  mode: 'auto',
  palette: 'sea',
  accent: '',
  corners: 'soft',
  font: 'archivo',
  text: 'normal',
  covers: 'normal',
  captions: 'full',
  view: 'covers',
  sort: 'recent',
  home: ['continue', 'waiting', 'planned'],
  groups: usualGroups,
  css: '',
}

export const sectionNames: Record<string, string> = {
  continue: t('Continue watching'),
  waiting: t('Waiting for new episodes'),
  planned: t('Saved for later'),
  favorites: t('Favorites'),
  added: t('Recently added'),
  paused: t('Paused'),
  completed: t('Recently finished'),
}

export interface LookControl {
  look: Look
  change: (patch: Partial<Look>) => void
  /** True when this device keeps a look of its own. */
  own: boolean
  setOwn: (own: boolean) => void
}

export const LookContext = createContext<LookControl>({ look: defaultLook, change: () => undefined, own: false, setOwn: () => undefined })
export const useLook = () => useContext(LookContext)

const ownKey = 'keeptrack-look-here'

/** The look kept on this device only, if there is one. */
export function readOwn(): Look | null {
  try {
    const text = localStorage.getItem(ownKey)
    return text ? { ...defaultLook, ...(JSON.parse(text) as Partial<Look>) } : null
  } catch {
    return null
  }
}

/** Returns false when the browser refuses to store it. */
export function writeOwn(look: Look | null): boolean {
  try {
    if (look) localStorage.setItem(ownKey, JSON.stringify(look))
    else localStorage.removeItem(ownKey)
    return true
  } catch {
    return false
  }
}

/** Shows a look. Opening any page with ?plain leaves out the person's CSS, in case it hides something. */
export function applyLook(look: Look, plain: boolean) {
  const root = document.documentElement
  const { mode, palette, corners, font, text, covers, accent } = look
  const attributes: Record<string, string> = { mode, palette, corners, font, text, covers }
  for (const [name, value] of Object.entries(attributes)) root.setAttribute(`data-${name}`, value)
  if (accent) {
    attributes.accent = 'own'
    root.setAttribute('data-accent', 'own')
    root.style.setProperty('--pick', accent)
  } else {
    root.removeAttribute('data-accent')
    root.style.removeProperty('--pick')
  }

  let style = document.getElementById('own-css')
  if (!style) {
    style = document.createElement('style')
    style.id = 'own-css'
    document.head.append(style)
  }
  const css = plain ? '' : look.css
  if (style.textContent !== css) style.textContent = css

  const background = getComputedStyle(root).backgroundColor
  for (const meta of document.querySelectorAll('meta[name="theme-color"]')) meta.setAttribute('content', background)
  try {
    localStorage.setItem('keeptrack-look', JSON.stringify({ attributes, pick: accent }))
  } catch {
    // Only the first paint of the next visit depends on this.
  }
}
