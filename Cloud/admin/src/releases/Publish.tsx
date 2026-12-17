import { useEffect, useRef, useState } from 'react'
import { bytes, platforms, type Manifest, type Release, type PublishJob, type UploadProgress } from '../model'
import { versionIssue } from './preflight'
import { Button, Dialog, Message, type DialogProps } from '../ui'

// Validate only what is needed for the preview and file picker. The server
// verifies the original signed bytes, platform rules and package integrity.
async function preview(file: File): Promise<Manifest> {
  if (file.size > 16 * 1024) throw new Error()
  const m = JSON.parse(await file.text())
  if (m?.product !== 'spark-sharkode' || typeof m.target !== 'string' || !Object.hasOwn(platforms, m.target)
      || !m.version || typeof m.version !== 'string' || !m.signature || typeof m.signature !== 'string'
      || (m.notes !== undefined && typeof m.notes !== 'string')) throw new Error()
  if (m.target === 'ios') {
    if (typeof m.store !== 'string' || !m.store) throw new Error()
  } else if (!Number.isInteger(m.size) || m.size <= 0 || m.size > 256 * 1024 * 1024) throw new Error()
  return m
}

interface PublishProps extends DialogProps {
  releases: Release[]
  publish: (job: PublishJob) => Promise<void>
  clearError: () => void
}

function Transfer({ progress }: { progress: UploadProgress }) {
  if (progress.phase === 'verify') {
    return <p role="status" className="transfer">传输完成，服务器正在验证发布内容…</p>
  }
  const percent = progress.total ? Math.min(100, Math.floor(progress.sent * 100 / progress.total)) : undefined
  return (
    <div className="transfer">
      <div>
        <span>{bytes(progress.sent)}{progress.total ? ' / ' + bytes(progress.total) : ''}</span>
        <strong>{percent === undefined ? '上传中' : percent + '%'}</strong>
      </div>
      <progress aria-label="上传进度" max={100} value={percent} />
    </div>
  )
}

export function Publish({ busy, warning, error, close, publish, clearError, releases }: PublishProps) {
  const [file, setFile] = useState<File>()
  const [manifest, setManifest] = useState<Manifest>()
  const [installer, setInstaller] = useState<File>()
  const [invalid, setInvalid] = useState(false)
  const [progress, setProgress] = useState<UploadProgress>()
  const current = useRef<AbortController | null>(null)
  useEffect(() => () => current.current?.abort(), [])

  useEffect(() => {
    if (!file) return
    let canceled = false
    preview(file).then(
      data => { if (!canceled) setManifest(data) },
      () => { if (!canceled) setInvalid(true) },
    )
    return () => { canceled = true }
  }, [file])

  const platform = manifest && platforms[manifest.target]
  const previous = releases.find(item => item.manifest.target === manifest?.target)
  const conflict = manifest ? versionIssue(manifest, previous) : ''
  let issue = invalid ? '请选择发布工具生成的签名 JSON 清单（最大 16 KiB）。' : conflict
  if (!issue && installer && manifest && platform) {
    if (!installer.name.toLowerCase().endsWith(platform.ext)) issue = '请选择 ' + platform.ext + ' 格式的安装包。'
    else if (installer.size !== manifest.size) issue = '安装包大小与清单不符，请重新选择。'
  }
  const ready = manifest && !issue && (manifest.target === 'ios' || installer)

  return (
    <Dialog warning={warning} title="发布客户端版本" busy={busy} close={close}>
      <form onSubmit={async event => {
        event.preventDefault()
        if (busy || current.current || !file || !ready) return
        const files = new FormData()
        files.append('manifest', file)
        if (installer && manifest.target !== 'ios') files.append('package', installer)
        const controller = new AbortController()
        current.current = controller
        setProgress({ phase: 'transfer', sent: 0 })
        try {
          await publish({ kind: 'publish', files, signal: controller.signal, progress: setProgress })
        } finally {
          current.current = null
          setProgress(undefined)
        }
      }}>
        <p className="dialog-text">每个平台只提供最新版本。请勿上传私钥或私密文件。</p>
        <label htmlFor="manifest">签名清单 <small>JSON</small></label>
        <input type="file" id="manifest" required disabled={busy} accept=".json,application/json"
          onChange={e => {
            setFile(e.target.files?.[0])
            setInvalid(false)
            setManifest(undefined)
            setInstaller(undefined)
            clearError()
          }} />
        {file && !manifest && !invalid && <p role="status">正在读取清单…</p>}
        {manifest && platform && (
          <div className="preview">
            <strong>{platform.name} · {platform.arch} · v{manifest.version}</strong>
            <p>{platform.ext ? bytes(manifest.size) : manifest.store}</p>
            {previous && <p>{previous.live ? '当前在架' : '上次发布（已下架）'}：v{previous.manifest.version}</p>}
            {manifest.notes && <p>{manifest.notes}</p>}
          </div>
        )}
        {platform?.ext && (
          <>
            <label htmlFor="installer">安装包 <small>{platform.ext} · 最大 256 MiB</small></label>
            <input type="file" id="installer" required disabled={busy || !!conflict} accept={platform.ext} onChange={e => {
              setInstaller(e.target.files?.[0])
              clearError()
            }} />
          </>
        )}
        {progress && <Transfer progress={progress} />}
        <Message type="error">{issue || error}</Message>
        <div className="dialog-actions">
          {busy
            ? <Button onClick={() => current.current?.abort()} disabled={progress?.phase !== 'transfer'}>停止上传</Button>
            : <Button onClick={close}>取消</Button>}
          <Button type="submit" variant="primary" disabled={!ready} busy={busy}>
            {!busy ? '验证并发布' : progress?.phase === 'verify' ? '正在验证…' : '正在上传…'}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}
