import { useCallback, useEffect, useRef, useState } from 'react'
import { AdminError, overview, send, unauthorized } from './api'
import { currentView } from './shell/navigation'
import type { Command, Overview } from './model'
import { record, type Sample } from './overview/samples'

export interface Dashboard {
  kind: 'ready'
  data: Overview
  samples: Sample[]
  deadline: number
  syncError?: string
}

type Screen = { kind: 'loading' | 'offline' | 'login' } | Dashboard

export function useAdmin() {
  const [view, setView] = useState(currentView)
  const [screen, setScreen] = useState<Screen>({ kind: 'loading' })
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [refreshing, setRefreshing] = useState(false)
  const reading = useRef<AbortController | null>(null)
  const writing = useRef(false)

  const signOut = useCallback((expired: boolean) => {
    reading.current?.abort()
    setError(expired ? '后台登录已过期，请重新登录。' : '')
    setScreen({ kind: 'login' })
  }, [])

  const refresh = useCallback(async (source: 'start' | 'manual' | 'poll' | 'change' | 'navigate') => {
    if (source === 'poll' && (reading.current || writing.current)) return
    reading.current?.abort()
    const read = new AbortController()
    reading.current = read
    const page = currentView()
    setView(page)
    if (source === 'start') setScreen({ kind: 'loading' })
    setRefreshing(source === 'manual')
    try {
      const requested = Date.now()
      const { data, sectionError } = await overview(read.signal, page)
      if (read.signal.aborted) return
      // The server's remaining lifetime avoids relying on synchronized clocks.
      const deadline = requested + (Date.parse(data.adminExpiresAt) - Date.parse(data.now))
      if (deadline <= Date.now()) return signOut(true)
      setScreen(old => ({
        kind: 'ready', data, deadline, syncError: sectionError,
        samples: record(old.kind === 'ready' ? old.samples : [], data),
      }))
    } catch (e) {
      if (read.signal.aborted) return
      if (unauthorized(e)) signOut(source !== 'start')
      else setScreen(old => old.kind === 'ready'
        ? { ...old, syncError: '刷新失败，显示上次同步的数据。' } : { kind: 'offline' })
    } finally {
      if (reading.current === read) {
        reading.current = null
        setRefreshing(false)
      }
    }
  }, [signOut])

  const deadline = screen.kind === 'ready' ? screen.deadline : undefined
  useEffect(() => {
    // Discard stale snapshots even if the relay is unreachable. Let an
    // already-submitted write finish rather than abandoning it mid-upload.
    if (deadline === undefined || busy) return
    const expire = () => { if (!writing.current) signOut(true) }
    const wake = () => { if (Date.now() >= deadline) expire() }
    const timer = window.setTimeout(expire, Math.max(0, deadline - Date.now()))
    document.addEventListener('visibilitychange', wake)
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', wake)
    }
  }, [deadline, busy, signOut])

  useEffect(() => {
    void refresh('start')
    return () => reading.current?.abort()
  }, [refresh])

  // Navigation cancels reads, never an in-progress upload. If the hash
  // changes during a write, apply it once the result has been delivered.
  useEffect(() => {
    if (screen.kind === 'login' || busy) return
    const navigate = () => {
      if (!writing.current && currentView() !== view) void refresh('navigate')
    }
    window.addEventListener('hashchange', navigate)
    navigate()
    return () => window.removeEventListener('hashchange', navigate)
  }, [busy, refresh, screen.kind, view])

  useEffect(() => {
    if (screen.kind !== 'ready') return
    const poll = () => { if (!document.hidden) void refresh('poll') }
    const timer = window.setInterval(poll, 5000)
    document.addEventListener('visibilitychange', poll)
    return () => {
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', poll)
    }
  }, [refresh, screen.kind])

  async function submit(action: Command): Promise<boolean> {
    if (writing.current) return false
    if (action.kind !== 'logout' && deadline !== undefined && Date.now() >= deadline) {
      signOut(true)
      return false
    }
    writing.current = true
    // 写入开始后，不能再用旧请求覆盖新状态（包括登出后的登录页）。
    reading.current?.abort()
    setRefreshing(false)
    setBusy(true)
    setError('')
    try {
      await send(action)
      if (action.kind === 'logout') signOut(false)
      else {
        if (action.kind === 'login') setScreen({ kind: 'loading' })
        void refresh('change')
      }
      return true
    } catch (e) {
      if (action.kind !== 'login' && unauthorized(e)) signOut(true)
      else if (e instanceof AdminError) {
        setError(e.message)
        if (e.status === 412 || e.status === 409 || action.kind === 'publish') void refresh('change')
      }
      else setError('无法确认操作结果，请检查网络后重试。')
      return false
    } finally {
      writing.current = false
      setBusy(false)
    }
  }

  const reload = () => refresh(screen.kind === 'offline' ? 'start' : 'manual')
  return { screen, view, reload, refreshing, submit, busy, error, clearError: () => setError('') }
}
