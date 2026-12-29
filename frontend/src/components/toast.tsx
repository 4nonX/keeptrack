import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'

type Tone = 'info' | 'error'
type Show = (message: string, tone?: Tone) => void

const ToastContext = createContext<Show>(() => undefined)

export const useToast = () => useContext(ToastContext)

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toast, setToast] = useState<{ message: string; tone: Tone } | null>(null)
  const timer = useRef<number>(undefined)
  const show = useCallback<Show>((message, tone = 'info') => {
    window.clearTimeout(timer.current)
    setToast({ message, tone })
    timer.current = window.setTimeout(() => setToast(null), tone === 'error' ? 8000 : 3500)
  }, [])
  const region = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const element = region.current
    if (!toast || !element?.showPopover) return
    // An open dialog covers everything but what came to the top after it, so each message is raised anew.
    element.showPopover()
    return () => element.hidePopover()
  }, [toast])
  return (
    <ToastContext value={show}>
      {children}
      <div ref={region} popover="manual" className="toast-region" role="status" aria-live="polite">
        {toast && <p className={`toast toast-${toast.tone}`}>{toast.message}</p>}
      </div>
    </ToastContext>
  )
}
