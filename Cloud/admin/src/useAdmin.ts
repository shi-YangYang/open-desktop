import { useCallback, useEffect, useRef, useState } from 'react'
import { AdminError, overview, send } from './api'
import type { Command, Overview } from './model'
import { record, type Sample } from './overview/samples'

type Screen =
  | { kind: 'loading' | 'offline' }
  | { kind: 'login' }
  | { kind: 'ready'; data: Overview; samples: Sample[]; stale: boolean }

const unauthorized = (e: unknown) => e instanceof AdminError && e.status === 401

export function useAdmin() {
  const [screen, setScreen] = useState<Screen>({ kind: 'loading' })
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [refreshing, setRefreshing] = useState(false)
  const reading = useRef<AbortController | null>(null)
  const writing = useRef(false)

  function signOut(expired: boolean) {
    setError(expired ? '登录已过期，请重新登录。' : '')
    setScreen({ kind: 'login' })
  }

  const refresh = useCallback(async (source: 'start' | 'manual' | 'poll' | 'change') => {
    if (source === 'poll' && (reading.current || writing.current)) return
    reading.current?.abort()
    const read = new AbortController()
    reading.current = read
    if (source === 'start') setScreen({ kind: 'loading' })
    setRefreshing(source === 'manual')
    try {
      const data = await overview(read.signal)
      if (read.signal.aborted) return
      setScreen(old => ({
        kind: 'ready', data, stale: false,
        samples: record(old.kind === 'ready' ? old.samples : [], data),
      }))
    } catch (e) {
      if (read.signal.aborted) return
      if (unauthorized(e)) signOut(source !== 'start')
      else setScreen(old => old.kind === 'ready' ? { ...old, stale: true } : { kind: 'offline' })
    } finally {
      if (reading.current === read) {
        reading.current = null
        setRefreshing(false)
      }
    }
  }, [])

  useEffect(() => {
    void refresh('start')
    return () => reading.current?.abort()
  }, [refresh])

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
        if (e.status === 412 || action.kind === 'publish') void refresh('change')
      }
      else setError('无法确认操作结果，请检查网络后重试。')
      return false
    } finally {
      writing.current = false
      setBusy(false)
    }
  }

  return { screen, refresh, refreshing, submit, busy, error, clearError: () => setError('') }
}
