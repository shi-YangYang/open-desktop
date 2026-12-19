import { useEffect, useState } from 'react'
import { Button, Confirmation, Message, PolicySwitch } from '@ui'

type Release = { version: string; size: number; signature: string; notes: string }
type Preference = { current: string; automatic: boolean }
type Download = { received: number; size: number }

export interface UpdateProps {
  viewers: number
  download: Download | null
  downloading: boolean
  setDownloading: (busy: boolean) => void
  showBadge: (enabled: boolean) => void
  refresh: () => Promise<void>
}

const mib = (bytes: number) => (bytes / 1048576).toFixed(1)
const failure = (e: unknown) => e instanceof Error ? e.message : '操作失败，请重试。'

function saveBinary(data: Blob, version: string) {
  const link = document.createElement('a')
  const url = URL.createObjectURL(data)
  link.href = url
  link.download = `spark-sharkode-${version}-windows-amd64.exe`
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 30000)
}

function Progress({ download, stopping, cancel }: {
  download: Download | null
  stopping: boolean
  cancel: () => void
}) {
  const percent = download ? Math.min(100, Math.floor(download.received * 100 / download.size)) : undefined
  const label = !download ? '正在准备下载…' : percent === 100 ? '正在校验安装包…' :
    `正在下载 ${percent}% · ${mib(download.received)} / ${mib(download.size)} MiB`
  return (
    <div id="transfer">
      <p role="status">{stopping ? '正在停止下载…' : label}</p>
      <progress id="download-bar" aria-label="安装包下载进度" value={percent} max={100} />
      <Button id="stop-download" busy={stopping} onClick={cancel}>停止下载</Button>
    </div>
  )
}

export function Updates({ viewers, download, downloading, setDownloading, showBadge, refresh }: UpdateProps) {
  const [session] = useState(() => new AbortController())
  const [config, setConfig] = useState<Preference>()
  const [loadError, setLoadError] = useState(false)
  const [saving, setSaving] = useState(false)
  const [checking, setChecking] = useState(false)
  const [release, setRelease] = useState<Release | null>(null)
  const [confirm, setConfirm] = useState(false)
  const [stopping, setStopping] = useState(false)
  const [message, setMessage] = useState('')
  const [error, setError] = useState('')
  const blocked = viewers > 0

  async function request(op: string, values: object) {
    const response = await fetch(`updates/${op}`, {
      method: 'POST', signal: session.signal,
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(values),
    })
    if (!response.ok) {
      const result = await response.json().catch(() => null)
      throw new Error(result?.error || '操作失败，请重试。')
    }
    return response
  }

  async function check() {
    setChecking(true)
    setRelease(null)
    setError('')
    setMessage('正在检查…')
    try {
      const result = await request('check', {})
      const { release }: { release: Release | null } = await result.json()
      setRelease(release)
      setMessage(release ? `可更新至 v${release.version} · ${mib(release.size)} MiB` : '当前已是最新版本。')
    } catch (e) {
      setMessage('')
      setError(failure(e))
    } finally {
      setChecking(false)
    }
  }

  async function load() {
    setLoadError(false)
    try {
      const response = await fetch('updates', { signal: session.signal })
      if (!response.ok) throw new Error()
      const pref: Preference = await response.json()
      setConfig(pref)
      if (pref.automatic) void check()
    } catch {
      setLoadError(true)
    }
  }

  useEffect(() => {
    void load()
    return () => session.abort()
  }, [session])

  useEffect(() => {
    showBadge(!!release)
    return () => showBadge(false)
  }, [release, showBadge])

  async function savePreference(enabled: boolean) {
    setSaving(true)
    setError('')
    try {
      await request('auto', { enabled })
      setConfig(current => current && { ...current, automatic: enabled })
    } catch (e) {
      setError(failure(e))
    } finally {
      setSaving(false)
    }
  }

  async function cancel() {
    if (!release) return
    setStopping(true)
    try {
      await request('cancel', { signature: release.signature })
    } catch (e) {
      setStopping(false)
      setError(failure(e))
    }
  }

  async function start(action: 'install' | 'save') {
    if (!release) return
    setConfirm(false)
    setError('')
    setMessage('')
    setDownloading(true)
    try {
      const { version, signature } = release
      const response = await request('install', { version, signature, action })
      if (action === 'save') {
        saveBinary(await response.blob(), version)
        setMessage('校验通过，请保存新版并关闭旧程序。')
      } else {
        await refresh()
      }
    } catch (e) {
      setError(failure(e))
    } finally {
      setStopping(false)
      if (!session.signal.aborted) setDownloading(false)
    }
  }

  return (
    <div className="settings-group" id="updates">
      <div className="head">
        <svg className="icon" aria-hidden="true"><use href="#down" /></svg>
        <div>
          <h2>客户端更新</h2>
          <small id="client-version">{config ? `当前版本 v${config.current}` : !loadError && '正在读取版本…'}</small>
        </div>
      </div>
      {loadError && <div className="config-error">
        <Message type="error">无法读取更新设置。</Message>
        <Button onClick={load}>重试</Button>
      </div>}
      {config && <>
        <PolicySwitch id="auto" label="启动时检查新版本" checked={config.automatic}
          disabled={checking || saving || downloading} onChange={savePreference} />
        <Button id="check" busy={checking} disabled={downloading || saving} onClick={check}>检查更新</Button>
      </>}
      {message && <p id="update-message" role="status">{message}</p>}
      <Message type="error">{error}</Message>
      {downloading && <Progress download={download} stopping={stopping} cancel={cancel} />}
      {release && !downloading && <div id="offer">
        {release.notes && <p id="newnotes">{release.notes}</p>}
        {blocked && <Message type="warning">请先断开远程连接，再下载更新。</Message>}
        <div className="actions">
          <Button id="install" variant="primary" disabled={blocked || saving} onClick={() => setConfirm(true)}>下载并更新</Button>
          <Button id="save" disabled={blocked || saving} onClick={() => start('save')}>另存新版</Button>
        </div>
        {confirm && <Confirmation title={`更新至 v${release.version}？`} busy={false} error=""
          close={() => setConfirm(false)} confirm="下载并更新" disabled={blocked || saving} proceed={() => start('install')}>
          <p>会先备份并替换当前程序，重新启动后生效。</p>
        </Confirmation>}
      </div>}
    </div>
  )
}
