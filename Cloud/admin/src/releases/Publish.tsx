import { useEffect, useState } from 'react'
import { bytes, platforms, type Manifest } from '../model'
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
  publish: (files: FormData) => void
  clearError: () => void
}

export function Publish({ busy, error, close, publish, clearError }: PublishProps) {
  const [file, setFile] = useState<File>()
  const [manifest, setManifest] = useState<Manifest>()
  const [installer, setInstaller] = useState<File>()
  const [invalid, setInvalid] = useState(false)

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
  let issue = invalid ? '请选择发布工具生成的签名 JSON 清单（最大 16 KiB）。' : ''
  if (installer && manifest && platform) {
    if (!installer.name.toLowerCase().endsWith(platform.ext)) issue = '请选择 ' + platform.ext + ' 格式的安装包。'
    else if (installer.size !== manifest.size) issue = '安装包大小与清单不符，请重新选择。'
  }
  const ready = manifest && !issue && (manifest.target === 'ios' || installer)

  return (
    <Dialog title="发布客户端版本" busy={busy} close={close}>
      <form onSubmit={event => {
        event.preventDefault()
        if (busy || !file || !ready) return
        const files = new FormData()
        files.append('manifest', file)
        if (installer && manifest.target !== 'ios') files.append('package', installer)
        publish(files)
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
            {manifest.notes && <p>{manifest.notes}</p>}
          </div>
        )}
        {platform?.ext && (
          <>
            <label htmlFor="installer">安装包 <small>{platform.ext} · 最大 256 MiB</small></label>
            <input type="file" id="installer" required disabled={busy} accept={platform.ext} onChange={e => {
              setInstaller(e.target.files?.[0])
              clearError()
            }} />
          </>
        )}
        <Message type="error">{issue || error}</Message>
        <div className="dialog-actions">
          <Button onClick={close} disabled={busy}>取消</Button>
          <Button type="submit" variant="primary" disabled={!ready} busy={busy}>
            {busy ? '正在上传并验证…' : '验证并发布'}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}
