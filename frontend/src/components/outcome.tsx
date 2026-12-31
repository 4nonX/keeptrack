import { useEffect, useRef, type ReactNode } from 'react'

import { messageOf } from '../api'
import { Notice } from './ui/layout'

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
  if (isPending) return busy ? <Said key="busy">{busy}</Said> : null
  if (error)
    return (
      <Said key="error" problem>
        {messageOf(error)}
      </Said>
    )
  return data !== undefined && children ? <Said key="done">{children(data)}</Said> : null
}

function Said({ problem = false, children }: { problem?: boolean; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    // Newer browsers return a promise here, which React would take for a cleanup function.
    void ref.current?.scrollIntoView({ block: 'nearest' })
  }, [])
  return (
    <Notice ref={ref} problem={problem} role={problem ? 'alert' : 'status'}>
      {children}
    </Notice>
  )
}
