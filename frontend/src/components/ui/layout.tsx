import type { ComponentProps, ReactNode } from 'react'

interface SectionProps extends Omit<ComponentProps<'section'>, 'title'> {
  title: ReactNode
  /** Goes to the other end of the line with the title. */
  aside?: ReactNode
}

/** A part of a page: a title and what belongs to it, at the same distance everywhere. */
export function Section({ title, aside, children, ...rest }: SectionProps) {
  return (
    <section {...rest}>
      <SectionHead aside={aside}>
        <h2>{title}</h2>
      </SectionHead>
      {children}
    </section>
  )
}

export function SectionHead({ aside, children }: { aside?: ReactNode; children: ReactNode }) {
  return (
    <header className="section-head">
      {children}
      {aside}
    </header>
  )
}

/** Buttons that belong together. In a dialog they stand at the end of the line. */
export function Actions({ children }: { children: ReactNode }) {
  return <div className="actions">{children}</div>
}

/** Something to know or to decide right now, set off from the rest. */
export function Notice({ problem = false, ...rest }: ComponentProps<'div'> & { problem?: boolean }) {
  return <div className={problem ? 'notice problem' : 'notice'} {...rest} />
}
