import { X } from 'lucide-react'
import { useEffect, useRef, type ReactNode } from 'react'

import { t } from '../language'
import { IconButton } from './ui/button'

export function Dialog({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const dialog = ref.current
    dialog?.showModal()
    return () => dialog?.close()
  }, [])
  return (
    <dialog
      ref={ref}
      className="dialog"
      aria-label={title}
      onCancel={(event) => {
        event.preventDefault()
        onClose()
      }}
      onClick={(event) => {
        if (event.target === ref.current) onClose()
      }}
    >
      <div className="dialog-body">
        <header>
          <h2>{title}</h2>
          <IconButton quiet icon={X} label={t('Close')} onClick={onClose} />
        </header>
        {children}
      </div>
    </dialog>
  )
}
