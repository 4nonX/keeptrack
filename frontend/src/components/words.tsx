import { cloneElement, Fragment, type ReactElement } from 'react'

import type { Values } from '../../../extension/translate.js'
import { pieces } from '../../../extension/translate.js'
import { fill, wording } from '../language'

interface WordsProps {
  /** English, with the parts that belong into an element marked by its number: "Open <0>Settings</0>." */
  text: string
  tags: ReactElement[]
  values?: Values
}

/** A translated sentence with links or other elements in it, which each language puts where they belong. */
export function Words({ text, tags, values = {} }: WordsProps) {
  return pieces(wording(text, values)).map(([part, number], index) => {
    const tag = tags[number]
    const words = fill(part, values)
    return <Fragment key={index}>{tag ? cloneElement(tag, undefined, words) : words}</Fragment>
  })
}
