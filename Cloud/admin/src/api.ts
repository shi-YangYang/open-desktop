import type { Command, Overview, PublishJob } from './model'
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

export const unauthorized = (e: unknown) => e instanceof AdminError && e.status === 401

export async function overview(signal: AbortSignal, pane: View): Promise<{ data: Overview; sectionError?: string }> {
  const response = await request('overview', { signal })
  const data = await response.json()
  if (!Array.isArray(data?.sessions) || !Array.isArray(data.releases)
      || ![data.now, data.started, data.adminExpiresAt].every(value => Number.isFinite(Date.parse(value)))) {
    throw new Error('服务器响应无效')
  }
  if (pane !== 'devices' && pane !== 'audit') return { data }

  // A failed detail request does not invalidate the session or the overview.
  try {
    if (pane === 'devices') {
      const [devices, policy] = await Promise.all(
        ['devices', 'device-policy'].map(async path => (await request(path, { signal })).json()),
      )
      if (!Array.isArray(devices) || typeof policy?.boundOnly !== 'boolean'
          || !Number.isInteger(policy.revision)) throw new Error('设备策略无效')
      data.directory = { ...policy, devices }
    } else {
      const audit = await (await request('audit', { signal })).json()
      if (!Array.isArray(audit?.events)) throw new Error('审计记录无效')
      data.audit = audit
    }
    return { data }
  } catch (error) {
    if (signal.aborted || unauthorized(error)) throw error
    return { data, sectionError: pane === 'devices' ? '设备权限加载失败。' : '操作审计加载失败。' }
  }
}

// Only the multipart transfer needs upload progress. All other requests
// keep the fetch path. The server commits only after independent validation.
function upload(job: PublishJob) {
  return new Promise<void>((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    const url = new URL('/v1/admin/releases', window.location.href).href
    const stop = () => xhr.abort()
    const canceled = () => reject(new AdminError('已停止上传，请核对版本列表后再重试。', 0))
    if (job.signal.aborted) return canceled()
    xhr.open('POST', url)
    xhr.setRequestHeader('X-Spark-Admin', '1')
    xhr.responseType = 'json'
    xhr.timeout = 780_000
    xhr.upload.onprogress = event => job.progress({
      phase: 'transfer', sent: event.loaded, total: event.lengthComputable ? event.total : undefined,
    })
    xhr.upload.onload = () => job.progress({ phase: 'verify' })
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
    xhr.send(job.files)
  })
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
      return upload(action)
  }
}
