import type { Command, Overview, PublishJob, ReleaseUpload } from './model'
import type { View } from './shell/navigation'

export class AdminError extends Error {
  constructor(message: string, readonly status: number) {
    super(message)
  }
}

async function request(path: string, options: RequestInit) {
  const timeout = AbortSignal.timeout(15_000)
  const response = await fetch('/v1/admin/' + path, {
    ...options,
    cache: 'no-store',
    credentials: 'same-origin',
    redirect: 'error',
    headers: { 'X-Spark-Admin': '1', ...options.headers },
    signal: options.signal ? AbortSignal.any([options.signal, timeout]) : timeout,
  })
  if (!response.ok) {
    const body = await response.json().catch(() => null)
    const message = typeof body?.error === 'string' ? body.error : '操作失败，请稍后重试。'
    throw new AdminError(message, response.status)
  }
  return response
}

export async function newActivationCode(): Promise<string> {
  const response = await request('activation', { method: 'POST' })
  const { code } = await response.json()
  if (typeof code !== 'string' || !/^[0-9]{8}$/.test(code)) throw new Error('未获取到激活码')
  return code
}

export const unauthorized = (e: unknown) => e instanceof AdminError && e.status === 401

export async function overview(signal: AbortSignal, pane: View): Promise<{ data: Overview; sectionError?: string }> {
  const response = await request('overview', { signal })
  const data = await response.json()
  if (!Array.isArray(data?.sessions) || !Array.isArray(data.releases)
      || ![data.now, data.started, data.adminExpiresAt].every(value => Number.isFinite(Date.parse(value)))) {
    throw new Error('服务器响应无效')
  }
  if (pane !== 'devices') return { data }

  // A failed detail request does not invalidate the session or the overview.
  try {
    const [devices, policy] = await Promise.all(
      ['devices', 'device-policy'].map(async path => (await request(path, { signal })).json()),
    )
    if (!Array.isArray(devices) || typeof policy?.boundOnly !== 'boolean'
        || !Number.isInteger(policy.revision)) throw new Error('设备策略无效')
    data.directory = { ...policy, devices }
    return { data }
  } catch (error) {
    if (signal.aborted || unauthorized(error)) throw error
    return { data, sectionError: '设备权限加载失败。' }
  }
}

// Only the multipart transfer needs upload progress. All other requests
// keep the fetch path. The server commits only after independent validation.
function upload(job: PublishJob, { target, version, manifest, installer }: ReleaseUpload) {
  return new Promise<void>((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    const params = new URLSearchParams({ target, version })
    const url = new URL('/v1/admin/releases?' + params, window.location.href).href
    const stop = () => xhr.abort()
    const canceled = () => reject(new AdminError('已停止上传，请核对版本列表后再重试。', 0))
    if (job.signal.aborted) return canceled()
    xhr.open('POST', url)
    xhr.setRequestHeader('X-Spark-Admin', '1')
    xhr.responseType = 'json'
    xhr.timeout = 780_000
    xhr.upload.onprogress = event => job.progress(target, {
      phase: 'transfer', sent: event.loaded, total: event.lengthComputable ? event.total : undefined,
    })
    xhr.upload.onload = () => job.progress(target, { phase: 'verify' })
    xhr.onabort = canceled
    xhr.onerror = () => reject(new AdminError('连接已中断，请先核对发布结果。', 0))
    xhr.ontimeout = () => reject(new AdminError('上传超时，请先核对发布结果。', 0))
    xhr.onload = () => {
      if (xhr.responseURL !== url) reject(new AdminError('发布地址已变化，请核对服务配置。', 0))
      else if (xhr.status === 204) resolve()
      else {
        const message = typeof xhr.response?.error === 'string' ? xhr.response.error : '发布失败，请核对清单与安装包。'
        reject(new AdminError(message, xhr.status))
      }
    }
    xhr.onloadend = () => job.signal.removeEventListener('abort', stop)
    job.signal.addEventListener('abort', stop, { once: true })
    const files = new FormData()
    files.append('manifest', manifest)
    if (installer) files.append('package', installer)
    xhr.send(files)
  })
}

// The relay allows one writer, and the proxy caps each request at 260 MiB.
// Keep the admin busy for the whole queue; each platform commits independently.
async function publish(job: PublishJob) {
  let failed = 0
  for (const item of job.uploads) {
    job.progress(item.target, { phase: 'transfer', sent: 0 })
    try {
      await upload(job, item)
      job.progress(item.target, { phase: 'done' })
    } catch (e) {
      if (!(e instanceof AdminError) || unauthorized(e)) throw e
      job.progress(item.target, { phase: 'failed', reason: job.signal.aborted ? '已停止' : e.message })
      if (job.signal.aborted || job.uploads.length === 1) throw e
      failed++
    }
  }
  if (failed) throw new AdminError(`${failed} 个系统未发布，请检查后重试。`, 0)
}

export function send(action: Command) {
  const post = { method: 'POST' }
  switch (action.kind) {
    case 'login':
      return request('login', { ...post, headers: { Authorization: 'Bearer ' + action.key } })
    case 'logout':
      return request('logout', post)
    case 'dingtalk':
      return request('dingtalk', {
        ...post, headers: { 'Content-Type': 'application/json', 'If-Match': action.revision },
        body: JSON.stringify({
          enabled: action.enabled, corpId: action.corpId, clientId: action.clientId,
          clientSecret: action.clientSecret, publicUrl: action.publicUrl,
        }),
      })
    case 'access':
      return request('device-policy', {
        ...post, headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ boundOnly: action.boundOnly, revision: action.revision }),
      })
    case 'policy':
    case 'revoke':
      return request('devices/' + encodeURIComponent(action.device.id) + '/' + action.kind, {
        ...post, headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          revision: action.device.revision,
          rights: action.kind === 'policy' ? action.device.rights : undefined,
        }),
      })
    case 'end':
      return request('sessions/' + encodeURIComponent(action.id) + '/end', post)
    case 'withdraw':
      return request('releases/' + action.target + '/' + encodeURIComponent(action.version) + '/withdraw', post)
    case 'publish':
      return publish(action)
  }
}
