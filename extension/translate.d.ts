/** Word lists by their English wording. Texts with a number in them have one entry for each plural form. */
export type Words = Record<string, string | Partial<Record<Intl.LDMLPluralRule, string>>>
export type Values = Record<string, string | number>

export const available: string[]
export function pickLanguage(wanted: readonly string[], lists?: string[]): { list: string; locale: string }
export function isRightToLeft(locale: string): boolean
export function speaker(
  words: Words,
  locale: string,
): {
  t: (text: string, values?: Values) => string
  wording: (text: string, values?: Values) => string
  said: (message: string) => string
  fill: (text: string, values: Values) => string
}
export function pieces(wording: string): [text: string, number: number][]
