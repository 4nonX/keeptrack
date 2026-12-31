import type { LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'

import { Button, IconButton } from './button'

interface TabsProps {
  label: string
  options: { value: string; name: string; count: number }[]
  value: string
  onPick: (value: string) => void
  /** A quiet button that belongs to the tabs. It stays in view when they don't all fit. */
  children?: ReactNode
}

export function Tabs({ label, options, value, onPick, children }: TabsProps) {
  return (
    <div className="tabs">
      <div role="group" aria-label={label}>
        {options.map((option) => (
          <Button key={option.value} variant="quiet" aria-pressed={option.value === value} onClick={() => onPick(option.value)}>
            <span>
              {option.name} <span className="nums count">{option.count}</span>
            </span>
          </Button>
        ))}
      </div>
      {children}
    </div>
  )
}

interface SegmentsProps<V extends string> {
  label: string
  options: { value: V; name: string; icon: LucideIcon }[]
  value: V
  onPick: (value: V) => void
}

/** Two or three ways to show the same thing, one of which is on. */
export function Segments<V extends string>({ label, options, value, onPick }: SegmentsProps<V>) {
  return (
    <div className="segments" role="group" aria-label={label}>
      {options.map((option) => (
        <IconButton key={option.value} quiet icon={option.icon} label={option.name} aria-pressed={option.value === value} onClick={() => onPick(option.value)} />
      ))}
    </div>
  )
}
