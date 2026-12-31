import { ChevronDown } from 'lucide-react'
import type { ComponentProps, FormEvent, ReactNode } from 'react'

/** A label above whatever is filled in. */
export function Field({ label, children }: { label: ReactNode; children: ReactNode }) {
  return (
    <label className="field">
      {label}
      {children}
    </label>
  )
}

/** The label of a field that shares its line with a button. */
export function FieldLabel({ htmlFor, children }: { htmlFor: string; children: ReactNode }) {
  return (
    <label className="field" htmlFor={htmlFor}>
      {children}
    </label>
  )
}

export function Select({ children, ...rest }: ComponentProps<'select'>) {
  return (
    <span className="select">
      <select {...rest}>{children}</select>
      <ChevronDown aria-hidden />
    </span>
  )
}

/** A checkbox with its label. */
export function Check({ children, ...rest }: Omit<ComponentProps<'input'>, 'type'>) {
  return (
    <label className="check">
      <input type="checkbox" {...rest} />
      <span>{children}</span>
    </label>
  )
}

/** One field and the button that sends it, next to each other. */
export function InlineForm({ onSubmit, children }: { onSubmit: () => void; children: ReactNode }) {
  const submit = (event: FormEvent) => {
    event.preventDefault()
    onSubmit()
  }
  return (
    <form className="joined" onSubmit={submit}>
      {children}
    </form>
  )
}
