import { useCallback, useEffect, useRef, useState } from 'react'
import type { Account, Action } from './Account'
import { command, commandText } from './native'

export type Download = { attempt: number; signature: string; received: number; size: number; installing: boolean }

export interface Snapshot {
  account: Account
  active: boolean
  status: string
  binding: string
  indicator: string
  elapsed: string
  viewers: number
  link: string
  number?: string
  password?: string
  invitation?: string
  seconds: number
  qr: string
  side: string
  clipboard: boolean
  sound: boolean
  playing: boolean
  installed: string
  download: Download | null
  expires: number
}

export function useSession() {
  const [account, setAccount] = useState<Account>()
  const [snapshot, setSnapshot] = useState<Snapshot>()
  const [offline, setOffline] = useState(false)
  const [busy, setBusy] = useState(false)
  const pending = useRef<AbortController | null>(null)
  const changing = useRef(false)
  const retryServer = useRef('')
  const previous = useRef('')

  const refresh = useCallback(async () => {
    if (changing.current) return
    pending.current?.abort()
    const request = pending.current = new AbortController()
    const timer = setTimeout(() => request.abort(), 5000)
    const started = Date.now()
    try {
      const raw = await commandText('status', undefined, request.signal)
      if (request !== pending.current || changing.current) return
      setOffline(false)
      // Keep the native health check, but don't rebuild an idle workspace
      // (including every device and tab) for an identical snapshot.
      if (previous.current === raw) return
      const data: Snapshot = JSON.parse(raw)
      previous.current = raw
      // Keep one-shot action errors until the next action or login transition.
      setAccount(last => last?.phase !== data.account.phase || data.account.phase === 'ready' || data.account.error
        ? data.account : last)
      setSnapshot(last => {
        if (data.account.phase !== 'ready') return undefined
        const expires = started + data.seconds * 1000
        return { ...data, expires: last?.link === data.link ? Math.min(last.expires, expires) : expires }
      })
    } catch {
      if (request === pending.current && !changing.current) setOffline(true)
    } finally {
      clearTimeout(timer)
      if (request === pending.current) pending.current = null
    }
  }, [])

  const action: Action = useCallback(async (op, value = '') => {
    if (changing.current) return
    pending.current?.abort()
    previous.current = ''
    changing.current = true
    retryServer.current = ''
    setBusy(true)
    try {
      const next = await command<Account>('account', { op, value })
      if (op === 'connect' && next.fixed && next.phase === 'server') retryServer.current = next.server
      if (next.phase !== 'ready') setSnapshot(undefined)
      setAccount(next)
      setOffline(false)
    } catch {
      setOffline(true)
    } finally {
      changing.current = false
      setBusy(false)
      await refresh()
    }
  }, [refresh])

  useEffect(() => {
    let disposed = false
    let retry: ReturnType<typeof setTimeout>
    let timer: ReturnType<typeof setInterval>
    // Restore the configured relay only. Never replay an authorization or session.
    const online = () => { if (retryServer.current) void action('connect', retryServer.current) }
    async function load() {
      let first: Account
      try {
        first = await command<Account>('account', undefined, AbortSignal.timeout(5000))
      } catch {
        // Only the startup endpoint reads the saved relay preference.
        if (!disposed) {
          setOffline(true)
          retry = setTimeout(load, 1500)
        }
        return
      }
      if (disposed) return
      setOffline(false)
      if (first.phase === 'server' && first.server && !first.error) {
        await action('connect', first.server)
      } else {
        setAccount(first)
        await refresh()
      }
      if (!disposed) timer = setInterval(() => { if (!pending.current) void refresh() }, 1500)
    }
    window.addEventListener('online', online)
    void load()
    return () => {
      disposed = true
      window.removeEventListener('online', online)
      pending.current?.abort()
      clearTimeout(retry)
      clearInterval(timer)
    }
  }, [refresh, action])
  return { account, busy, action, offline, snapshot, refresh }
}
