import type { Command, Overview } from './model'

export class AdminError extends Error {
  constructor(message: string, readonly status: number) {
    super(message)
  }
}

async function request(path: string, options: RequestInit) {
  const timeout = AbortSignal.timeout(path === 'releases' ? 780_000 : 15_000)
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

export async function overview(signal: AbortSignal): Promise<Overview> {
  const response = await request('overview', { signal })
  const data = await response.json()
  if (!Array.isArray(data?.sessions) || !Array.isArray(data.releases)
      || !Number.isFinite(Date.parse(data.now)) || !Number.isFinite(Date.parse(data.started))) {
    throw new Error('服务器响应无效')
  }
  return data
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
        body: JSON.stringify({ enabled: action.enabled, corpId: action.corpId }),
      })
    case 'end':
      return request('sessions/' + encodeURIComponent(action.id) + '/end', post)
    case 'withdraw':
      return request('releases/' + action.target + '/' + encodeURIComponent(action.version) + '/withdraw', post)
    case 'publish':
      return request('releases', { ...post, body: action.files })
  }
}
