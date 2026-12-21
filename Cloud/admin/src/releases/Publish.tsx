import { useEffect, useRef, useState } from 'react'
import { CheckCircle2, FileJson, Package, UploadCloud } from 'lucide-react'
import { Button, Dialog, Message, type DialogProps } from '@ui'
import { bytes, platforms, targets, type Release, type PublishJob, type Target, type UploadProgress } from '../model'
import { packageTypes, releaseName, selectFiles, type Selection } from './preflight'
import { releasePlan, type Progress } from './queue'
import { BatchQueue } from './BatchQueue'

interface PublishProps extends DialogProps {
  target?: Target
  releases: Release[]
  publish: (job: PublishJob) => Promise<void>
  clearError: () => void
}

function FileSlot({ id, accept, hint, file, choose }: {
  id: 'installer' | 'manifest'
  accept: string
  hint: string
  file?: File
  choose: (files: FileList | null) => void
}) {
  const isPackage = id === 'installer'
  const Icon = isPackage ? Package : FileJson
  const title = isPackage ? '安装包' : '在线更新清单（含签名）'
  return (
    <label className="release-slot" htmlFor={id}>
      <Icon size={21} aria-hidden />
      <span><strong>{title}</strong><code>{file?.name ?? hint}</code></span>
      <span>{file ? '更换' : '选择'}</span>
      <input id={id} type="file" accept={accept} aria-label={title} onChange={event => {
        choose(event.currentTarget.files)
        event.currentTarget.value = ''
      }} />
    </label>
  )
}

function Transfer({ progress }: { progress: UploadProgress }) {
  if (progress.phase === 'verify') {
    return <p role="status" className="transfer">传输完成，服务器正在验证发布内容…</p>
  }
  if (progress.phase !== 'transfer') return null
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

export function Publish({ target, busy, warning, error, close, publish, clearError, releases }: PublishProps) {
  const platform = target && platforms[target]
  const [files, setFiles] = useState<Selection>({})
  const [inputs, setInputs] = useState<Record<string, string>>({})
  const [invalid, setInvalid] = useState('')
  const [checking, setChecking] = useState(false)
  const [dragging, setDragging] = useState(false)
  const [progress, setProgress] = useState<Progress>({})
  const current = useRef<AbortController | null>(null)
  useEffect(() => () => current.current?.abort(), [])

  async function choose(selection: FileList | null) {
    if (!selection?.length || busy || current.current) return
    clearError()
    setInvalid('')
    const controller = new AbortController()
    current.current = controller
    setChecking(true)
    try {
      const picked = await selectFiles([...selection], files, controller.signal, target)
      setFiles({ ...files, ...picked })
      const next = { ...progress }
      for (const t of targets) if (picked[t]) delete next[t]
      setProgress(next)
    } catch (e) {
      if (!controller.signal.aborted) setInvalid(e instanceof SyntaxError ? '无法解析 JSON，请选择签名清单。' : (e as Error).message)
    } finally {
      current.current = null
      setChecking(false)
    }
  }

  function remove(t: Target) {
    clearError()
    setInvalid('')
    setFiles({ ...files, [t]: undefined })
    setProgress({ ...progress, [t]: undefined })
  }

  const plan = releasePlan(files, releases, progress, inputs, !target)
  const ready = plan.uploads.length > 0 && !checking && !invalid
  const active = Object.values(progress).find(state => state?.phase === 'transfer' || state?.phase === 'verify')
  const single = target && files[target]
  const previous = releases.find(item => item.manifest.target === target)
  const manifest = single?.manifest?.data
  const expected = target ? releaseName(target, manifest?.version) : ''
  const issue = invalid || (target && plan.rows[0]?.issue)
  const picker = target ? '一起选择两个文件' : '选择多个文件'
  const retry = plan.rows.some(row => row.state?.phase === 'failed' || row.state?.phase === 'done')

  async function submit() {
    if (current.current || !ready) return
    const controller = new AbortController()
    current.current = controller
    try {
      await publish({
        kind: 'publish', uploads: plan.uploads, signal: controller.signal,
        progress: (t, state) => setProgress(prev => ({ ...prev, [t]: state })),
      })
    } finally {
      current.current = null
    }
  }

  return (
    <Dialog warning={warning} title={platform ? `发布 ${platform.name} · ${platform.arch}` : '批量更新'} busy={busy} close={close}>
      <form className="publish-form" data-batch={!target} onDragOver={event => {
        event.preventDefault()
        if (!busy && !checking) setDragging(true)
      }} onDragLeave={event => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDragging(false)
      }} onDrop={event => {
        event.preventDefault()
        setDragging(false)
        void choose(event.dataTransfer.files)
      }} onSubmit={event => {
        event.preventDefault()
        void submit()
      }}>
        <div className="release-versions">
          {plan.fields.map(field => (
            <label key={field.key} className="policy-field">
              <strong>{field.label}</strong>
              <input aria-label={field.label} name={field.key} placeholder="请输入版本号，例如 0.1.1"
                required autoComplete="off" spellCheck={false} autoCapitalize="none"
                disabled={busy || field.disabled} value={field.value} aria-invalid={!!field.issue}
                onChange={event => {
                  clearError()
                  setInputs({ ...inputs, [field.key]: event.currentTarget.value })
                }} />
              {field.issue && <span className="issue" role="alert">{field.issue}</span>}
            </label>
          ))}
        </div>
        <fieldset className="release-picker" aria-label="发布文件" disabled={busy || checking} data-dragging={dragging}>
          {(!platform || platform.ext) && (
            <label className="release-both">
              <UploadCloud size={20} aria-hidden />{picker}<span>或拖入此处</span>
              {!target && <small>每个系统选择安装包和同名 .json 签名清单</small>}
              <input type="file" multiple accept={[...(platform ? [platform.ext] : packageTypes), '.json'].join(',')}
                aria-label={picker} onChange={event => {
                  void choose(event.currentTarget.files)
                  event.currentTarget.value = ''
                }} />
            </label>
          )}
          {platform ? <>
            {platform.ext
              ? <FileSlot id="installer" file={single?.installer} choose={choose} hint={expected} accept={platform.ext} />
              : <p className="dialog-text">上传包含 App Store 或 TestFlight 链接的签名清单。</p>}
            <FileSlot id="manifest" file={single?.manifest?.file} choose={choose}
              hint={(single?.installer?.name ?? expected) + '.json'} accept=".json,application/json" />
          </> : <BatchQueue rows={plan.rows} remove={remove} />}
        </fieldset>
        <div className="release-check" role="status">
          {previous && <span>{previous.live ? '当前' : '已下架'} v{previous.manifest.version}</span>}
          {checking ? '正在核对文件…' : issue ? <strong className="issue">{issue}</strong>
            : manifest ? <strong>{!plan.rows[0]?.missing && <CheckCircle2 size={15} aria-hidden />}v{manifest.version}
              {platform?.ext ? ` · ${bytes(manifest.size)} · ${plan.rows[0]?.missing || '文件匹配'}` : ' · 商店更新'}</strong>
            : single?.installer ? '待选择在线更新清单' : null}
        </div>
        {manifest && !issue && (manifest.store || manifest.notes) && <div className="release-preview">
          {manifest.store && <p>{manifest.store}</p>}
          {manifest.notes && <p>{manifest.notes}</p>}
        </div>}
        {active && <Transfer progress={active} />}
        <Message type="error">{error}</Message>
        <div className="dialog-actions">
          {(!target || previous?.live) && <small>发布成功后自动删除该系统的旧版文件。</small>}
          {busy
            ? <Button onClick={() => current.current?.abort()} disabled={active?.phase !== 'transfer'}>停止上传</Button>
            : <Button onClick={close}>取消</Button>}
          <Button type="submit" variant="primary" disabled={!ready} busy={busy}>
            {busy ? active?.phase === 'verify' ? '正在验证…' : '正在上传…'
              : target ? '验证并发布' : retry ? '重试未发布项' : '批量发布'}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}
