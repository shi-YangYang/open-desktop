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

interface ConfirmationProps extends DialogProps {
  title: string
  confirm: string
  cancel?: string
  danger?: boolean
  disabled?: boolean
  proceed: () => void
  children: ReactNode
}

export function Confirmation({
  confirm, cancel = '取消', danger, disabled, proceed, error, children, ...dialog
}: ConfirmationProps) {
  return (
    <Dialog {...dialog}>
      {children}
      <Message type="error">{error}</Message>
      <div className="dialog-actions">
        <Button disabled={dialog.busy} onClick={dialog.close}>{cancel}</Button>
        <Button variant={danger ? 'danger' : 'primary'} busy={dialog.busy} disabled={disabled} onClick={proceed}>
          {confirm}
        </Button>
      </div>
    </Dialog>
  )
}

interface SwitchProps {
  id?: string
  label: string
  description?: string
  checked: boolean
  disabled?: boolean
  onChange: (checked: boolean) => void
}

export function PolicySwitch({ id, label, description, checked, disabled, onChange }: SwitchProps) {
  return (
    <label className="policy-row">
      {description ? <span><strong>{label}</strong><small>{description}</small></span> : label}
      <input id={id} type="checkbox" role="switch" className="policy-switch" aria-label={label}
        checked={checked} disabled={disabled} onChange={event => onChange(event.target.checked)} />
    </label>
  )
}
