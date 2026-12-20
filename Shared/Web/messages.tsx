import { useEffect, useLayoutEffect, useState, type InvalidEvent } from 'react'
import { createPortal } from 'react-dom'
import { AnimatePresence } from 'motion/react'
import { Alert } from './beui'

type Kind = 'success' | 'info' | 'warning' | 'error'
type Entry = { type: Kind; text: string; expires: number }
const events = new EventTarget()

function notify(type: Kind, text: string) {
  if (!text) return
  const duration = type === 'error' || type === 'warning' ? 4500 : 2800
  events.dispatchEvent(new CustomEvent<Entry>('message', { detail: { type, text, expires: Date.now() + duration } }))
}

export const message = {
  success: (text: string) => notify('success', text),
  info: (text: string) => notify('info', text),
  warning: (text: string) => notify('warning', text),
  error: (text: string) => notify('error', text),
}

// Status polling should only announce a transition, not every response.
export function Message({ type, children }: { type: Kind; children: string }) {
  useEffect(() => notify(type, children), [type, children])
  return null
}

export function invalidMessage(text: string) {
  return (event: InvalidEvent<HTMLInputElement>) => {
    event.preventDefault()
    event.currentTarget.focus()
    message.warning(text)
  }
}

export function Messages() {
  const [items, setItems] = useState<Entry[]>([])
  const [target, setTarget] = useState<Element>(document.body)
  useLayoutEffect(() => {
    function receive(event: Event) {
      const item = (event as CustomEvent<Entry>).detail
      setItems(list => [...list.filter(current => current.text !== item.text).slice(-2), item])
    }
    events.addEventListener('message', receive)
    return () => events.removeEventListener('message', receive)
  }, [])

  useEffect(() => {
    if (!items.length) return
    const next = Math.min(...items.map(item => item.expires))
    const timer = window.setTimeout(() => {
      const now = Date.now()
      setItems(list => list.filter(item => item.expires > now))
    }, next - Date.now())
    return () => clearTimeout(timer)
  }, [items])

  // A modal or full-screen viewer is above every z-index in the page.
  const visible = items.length > 0
  useLayoutEffect(() => {
    if (!visible) return
    const sync = () => setTarget(document.querySelector('dialog[open]') ?? document.fullscreenElement ?? document.body)
    sync()
    const dialogs = new MutationObserver(sync)
    dialogs.observe(document.body, { subtree: true, attributes: true, attributeFilter: ['open'] })
    document.addEventListener('fullscreenchange', sync)
    return () => {
      dialogs.disconnect()
      document.removeEventListener('fullscreenchange', sync)
    }
  }, [visible])

  return createPortal(
    <div className="message-stack">
      <AnimatePresence>
        {items.map(({ type, text }) =>
          <Alert key={text} variant={type === 'error' ? 'destructive' : type}>{text}</Alert>
        )}
      </AnimatePresence>
    </div>, target,
  )
}
