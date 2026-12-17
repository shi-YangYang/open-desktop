import { LoaderCircle, X } from 'lucide-react'
import { useId, useLayoutEffect, useRef, type ReactNode } from 'react'
import * as beUI from './beui'

type ButtonProps = beUI.ButtonProps & {
  variant?: 'primary' | 'outline' | 'ghost' | 'danger' | 'remove'
  busy?: boolean
}

export function Button({ variant = 'outline', busy, disabled, className = '', children, ...props }: ButtonProps) {
  return (
    <beUI.Button
      {...props}
      className={`button ${variant} ${className}`}
      disabled={disabled || busy}
      aria-busy={busy}
    >
      {busy && <Spinner />}
      {children}
    </beUI.Button>
  )
}

export function Spinner() {
  return <LoaderCircle aria-hidden size={17} className="spinner" />
}

interface MessageProps {
  type: 'success' | 'warning' | 'error'
  children: string
}

export function Message({ type, children }: MessageProps) {
  if (!children) return null
  return <beUI.Alert variant={type === 'error' ? 'destructive' : type}>{children}</beUI.Alert>
}

export function Status({ tone, children }: { tone: beUI.BadgeStatus; children: string }) {
  return <beUI.AnimatedBadge status={tone}>{children}</beUI.AnimatedBadge>
}

export interface DialogProps {
  warning?: string
  busy: boolean
  error: string
  close: () => void
}

export function Dialog({ title, busy, close, children, warning }: Omit<DialogProps, 'error'> & {
  title: string
  children: ReactNode
}) {
  const ref = useRef<HTMLDialogElement>(null)
  const id = useId()
  useLayoutEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    return () => dialog.close()
  }, [])
  return (
    <dialog ref={ref} aria-labelledby={id} onCancel={event => {
      event.preventDefault()
      if (!busy) close()
    }}>
      <div className="dialog-header">
        <h2 id={id}>{title}</h2>
        <Button variant="ghost" className="icon-button" aria-label="关闭" disabled={busy} onClick={close}>
          <X aria-hidden size={19} />
        </Button>
      </div>
      {warning && <Message type="warning">{warning}</Message>}
      {children}
    </dialog>
  )
}
