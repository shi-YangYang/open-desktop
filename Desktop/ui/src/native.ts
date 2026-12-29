export type Platform = 'windows' | 'darwin' | 'linux'
type Startup = { platform: Platform; stream: string; pinned: boolean }
type Result = { status: number; body: string }
type Invoke = <T>(name: string, args?: Record<string, unknown> | Uint8Array) => Promise<T>

declare global {
  interface Window {
    __TAURI__: { core: { invoke: Invoke } }
    encoderAvailable(enabled: boolean, stream?: string): void
  }
}

export const invoke: Invoke = window.__TAURI__.core.invoke
let channel: string

export async function launch() {
  const boot = await invoke<Startup>('launch')
  channel = boot.stream
  return boot
}

export function stream(path: string) {
  return new URL(path, channel)
}

// No server for controls. The response preserves the Go handlers' status
// codes and JSON errors; cancellation invalidates obsolete UI requests.
export async function desktop(path: string, options: RequestInit = {}): Promise<Response> {
  const { signal, method = 'GET', body = '' } = options
  signal?.throwIfAborted()
  const result = invoke<Result>('request', { method, path, body })
  let cancel: (() => void) | undefined
  try {
    const { status, body: text } = await (signal ? Promise.race([result, new Promise<never>((_, reject) => {
      cancel = () => reject(signal.reason)
      signal.addEventListener('abort', cancel, { once: true })
    })]) : result)
    return new Response(text || null, { status })
  } finally {
    if (cancel) signal?.removeEventListener('abort', cancel)
  }
}

export async function commandText(path: string, data?: object, signal?: AbortSignal) {
  const response = await desktop(path, data ? { method: 'POST', body: JSON.stringify(data), signal } : { signal })
  if (!response.ok) {
    const failure = await response.json().catch(() => null)
    throw new Error(failure?.error || '操作未完成，请稍后重试。')
  }
  return response.text()
}

export async function command<T = void>(path: string, data?: object, signal?: AbortSignal): Promise<T> {
  const text = await commandText(path, data, signal)
  return (text ? JSON.parse(text) : undefined) as T
}
