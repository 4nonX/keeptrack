import type { ComponentProps, ReactNode } from 'react'

export function List({ className = '', ...rest }: ComponentProps<'ul'>) {
  return <ul className={`list ${className}`.trim()} {...rest} />
}

interface ListRowProps {
  title: ReactNode
  /** What else there is to know, below the title. */
  note?: ReactNode
  /** Buttons at the end of the row. */
  children?: ReactNode
}

export function ListRow({ title, note, children }: ListRowProps) {
  return (
    <li>
      <div className="list-text">
        <div className="list-title">{title}</div>
        {note && <div className="muted">{note}</div>}
      </div>
      {children && <div className="list-actions">{children}</div>}
    </li>
  )
}

/** A whole row that can be clicked. */
export function RowButton(props: ComponentProps<'button'>) {
  return <button type="button" className="row-button" {...props} />
}
