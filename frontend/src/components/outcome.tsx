import { useEffect, useRef, type ReactNode } from 'react'

import { messageOf } from '../api'

interface OutcomeProps<R> {
  /** What useAction returned. */
  action: { isPending: boolean; error: Error | null; data: R | undefined }
  /** What to say while it runs, for actions that take long. */
  busy?: string
  children?: (result: R) => ReactNode
}

/** Says next to a button how its action went, and stays until the next try. */
export function Outcome<R>({ action, busy, children }: OutcomeProps<R>) {
  const { isPending, error, data } = action
  if (isPending) return busy ? <Notice key="busy">{busy}</Notice> : null
  if (error)
    return (
      <Notice key="error" problem>
        {messageOf(error)}
      </Notice>
    )
  return data !== undefined && children ? <Notice key="done">{children(data)}</Notice> : null
}

function Notice({ problem = false, children }: { problem?: boolean; children: ReactNode }) {
  const ref = useRef<HTMLParagraphElement>(null)
  useEffect(() => {
    // Newer browsers return a promise here, which React would take for a cleanup function.
    void ref.current?.scrollIntoView({ block: 'nearest' })
  }, [])
  return (
    <p ref={ref} className={problem ? 'notice problem' : 'notice'} role={problem ? 'alert' : 'status'}>
      {children}
    </p>
  )
}
