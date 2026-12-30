import { desktop } from './native'
import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { Button, Confirmation, message, Message, PolicySwitch } from '@ui'
import type { Download } from './useSession'

type Release = { version: string; target: string; size: number; signature: string; notes: string }
type Preference = { current: string; automatic: boolean }
class Withdrawn extends Error {}

export interface UpdateProps {
  visible: boolean
  viewers: number
  download: Download | null
  downloading: boolean
  setDownloading: (busy: boolean) => void
  showBadge: (enabled: boolean) => void
  refresh: () => Promise<void>
}

const mib = (bytes: number) => (bytes / 1048576).toFixed(1)
const failure = (e: unknown) => e instanceof Error ? e.message : '操作失败，请重试。'

function Progress({ download, stopping, cancel }: {
  download: Download | null
  stopping: boolean
  cancel: () => void
}) {
  const percent = download ? Math.min(100, Math.floor(download.received * 100 / download.size)) : undefined
  const label = !download ? '正在准备下载…' : download.installing ? '正在安装更新…' : percent === 100 ? '正在校验安装包…' :
    `正在下载 ${percent}% · ${mib(download.received)} / ${mib(download.size)} MiB`
  return (
    <div id="transfer">
      <p role="status">{stopping ? '正在停止下载…' : label}</p>
      <progress id="download-bar" aria-label="安装包下载进度" value={percent} max={100} />
      {download && !download.installing && download.received < download.size &&
        <Button id="stop-download" busy={stopping} onClick={cancel}>停止下载</Button>}
    </div>
  )
}

export function Updates({ visible, viewers, download, downloading, setDownloading, showBadge, refresh }: UpdateProps) {
  const [session] = useState(() => new AbortController())
  const [config, setConfig] = useState<Preference>()
  const [loadError, setLoadError] = useState(false)
  const [saving, setSaving] = useState(false)
  const [checking, setChecking] = useState(false)
  const missedStartup = useRef(false)
  const [release, setRelease] = useState<Release | null>(null)
  const [confirm, setConfirm] = useState(false)
  const [stopping, setStopping] = useState(0)
  const blocked = viewers > 0
  const portable = release?.target === 'windows-amd64'

  async function request(op: string, values: object) {
    const response = await desktop(`updates/${op}`, {
      method: 'POST', signal: session.signal,
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(values),
    })
    if (!response.ok) {
      if (op === 'install' && response.status === 410) throw new Withdrawn()
      const result = await response.json().catch(() => null)
      throw new Error(result?.error || '操作失败，请重试。')
    }
    return response
  }

  async function check(automatic = false, withdrawn?: string) {
    missedStartup.current = false
    setChecking(true)
    setRelease(null)
    try {
      const result = await request('check', {})
      const { release }: { release: Release | null } = await result.json()
      if (withdrawn && (!release || release.signature === withdrawn)) {
        message.info('该版本暂不可用，请稍后再检查。')
        return
      }
      setRelease(release)
      if (withdrawn) message.info('版本已变更，请确认后再下载。')
      if (!automatic && !release) message.success('当前已是最新版本。')
    } catch (e) {
      missedStartup.current = automatic
      if (!automatic && !session.signal.aborted) message.error(failure(e))
    } finally {
      setChecking(false)
    }
  }

  async function load() {
    setLoadError(false)
    try {
      const response = await desktop('updates', { signal: session.signal })
      if (!response.ok) throw new Error()
      const pref: Preference = await response.json()
      setConfig(pref)
      if (pref.automatic && !downloading) void check(true)
    } catch {
      setLoadError(true)
    }
  }

  const online = useEffectEvent(() => {
    if (missedStartup.current && config?.automatic && !saving && !checking && !downloading) void check(true)
  })
  useEffect(() => {
    void load()
    window.addEventListener('online', online)
    return () => {
      window.removeEventListener('online', online)
      session.abort()
    }
  }, [session])

  useEffect(() => {
    showBadge(!!release)
    return () => showBadge(false)
  }, [release, showBadge])

  async function savePreference(enabled: boolean) {
    setSaving(true)
    try {
      await request('auto', { enabled })
      setConfig(current => current && { ...current, automatic: enabled })
    } catch (e) {
      if (!session.signal.aborted) message.error(failure(e))
    } finally {
      setSaving(false)
    }
  }

  async function cancel() {
    if (!download) return
    const { signature, attempt } = download
    setStopping(attempt)
    try {
      await request('cancel', { signature, attempt })
    } catch (e) {
      setStopping(current => current === attempt ? 0 : current)
      if (!session.signal.aborted) message.error(failure(e))
    }
  }

  async function start(action: 'install' | 'save') {
    if (!release) return
    setConfirm(false)
    setDownloading(true)
    try {
      const { version, signature } = release
      const response = await request('install', { version, signature, action })
      if (response.status === 204) {
        message.info('已停止下载。')
        return
      }
      if (action === 'save') {
        const { saved } = await response.json()
        message.success(`已校验并保存至下载目录：${saved}`)
      }
    } catch (e) {
      if (session.signal.aborted) return
      // Refresh the offer once, never replay a download or installation.
      if (e instanceof Withdrawn) void check(false, release.signature)
      else message.error(failure(e))
    } finally {
      if (!session.signal.aborted) {
        await refresh()
        setStopping(0)
        setDownloading(false)
      }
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
        {visible && <Message type="error">无法读取更新设置。</Message>}
        <Button onClick={load}>重新读取更新设置</Button>
      </div>}
      {config && <>
        <PolicySwitch id="auto" label="启动时检查新版本" checked={config.automatic}
          disabled={checking || saving || downloading} onChange={savePreference} />
        <Button id="check" busy={checking} disabled={downloading || saving} onClick={() => check()}>{checking ? '正在检查…' : '检查更新'}</Button>
      </>}
      {downloading && <Progress download={download} stopping={stopping === download?.attempt} cancel={cancel} />}
      {release && !downloading && <div id="offer">
        <p>可更新至 v{release.version} · {mib(release.size)} MiB</p>
        {release.notes && <p id="newnotes">{release.notes}</p>}
        {blocked ? <small>远程连接结束后可下载更新。</small> : !portable && <small>更新完成后自动重启。</small>}
        <div className="actions">
          <Button id="install" variant="primary" disabled={blocked || saving}
            onClick={() => portable ? setConfirm(true) : start('install')}>下载并更新</Button>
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
