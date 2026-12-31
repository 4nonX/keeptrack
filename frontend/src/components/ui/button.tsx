import type { LucideIcon } from 'lucide-react'
import type { ComponentProps, ReactNode } from 'react'
import { Link } from 'react-router'

/** main: the one thing to do here. danger: it deletes something. quiet: no frame, for tab strips, rows and headers. */
type Variant = 'plain' | 'main' | 'danger' | 'quiet'

interface Look {
  variant?: Variant | undefined
  icon?: LucideIcon | undefined
}

/** The classes of a button, for the few elements that can't be one of these components. */
export const buttonClass = (variant: Variant = 'plain', more = '') => ['button', variant !== 'plain' && `button-${variant}`, more].filter(Boolean).join(' ')

export function Button({ variant, icon: Icon, className, children, ...rest }: ComponentProps<'button'> & Look) {
  return (
    <button type="button" className={buttonClass(variant, className)} {...rest}>
      {Icon && <Icon aria-hidden />}
      {children}
    </button>
  )
}

/** Looks like a button and leads to another page of KeepTrack. */
export function ButtonLink({ variant, icon: Icon, className, children, ...rest }: ComponentProps<typeof Link> & Look) {
  return (
    <Link className={buttonClass(variant, className)} {...rest}>
      {Icon && <Icon aria-hidden />}
      {children}
    </Link>
  )
}

/** The same for any other address, such as a download or another site. */
export function ButtonAnchor({ variant, icon: Icon, className, children, ...rest }: ComponentProps<'a'> & Look) {
  return (
    <a className={buttonClass(variant, className)} {...rest}>
      {Icon && <Icon aria-hidden />}
      {children}
    </a>
  )
}

interface IconLook {
  icon: LucideIcon
  /** What it does. Screen readers say it, and it shows when the mouse rests on the button. */
  label: string
  quiet?: boolean
}

const iconClass = (quiet: boolean) => buttonClass(quiet ? 'quiet' : 'plain', 'icon-button')

export function IconButton({ icon: Icon, label, quiet = false, ...rest }: ComponentProps<'button'> & IconLook) {
  return (
    <button type="button" className={iconClass(quiet)} aria-label={label} title={label} {...rest}>
      <Icon aria-hidden />
    </button>
  )
}

export function IconLink({ icon: Icon, label, quiet = false, ...rest }: ComponentProps<typeof Link> & IconLook) {
  return (
    <Link className={iconClass(quiet)} aria-label={label} title={label} {...rest}>
      <Icon aria-hidden />
    </Link>
  )
}

/** A button within a sentence or next to a heading, which looks like a link. */
export function TextButton(props: ComponentProps<'button'>) {
  return <button type="button" className="link" {...props} />
}

interface FileButtonProps {
  accept: string
  disabled?: boolean
  onFile: (file: File) => void
  children: ReactNode
}

export function FileButton({ accept, disabled, onFile, children }: FileButtonProps) {
  return (
    <label className={buttonClass('plain', 'file-button')}>
      {children}
      <input
        type="file"
        accept={accept}
        disabled={disabled}
        onChange={(e) => {
          const file = e.target.files?.[0]
          e.target.value = '' // the same file can be chosen again
          if (file) onFile(file)
        }}
      />
    </label>
  )
}
