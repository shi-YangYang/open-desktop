export const platforms = {
  'darwin-arm64': { name: 'macOS', arch: 'Apple 芯片', ext: '.dmg' },
  'windows-amd64': { name: 'Windows', arch: 'x64', ext: '.exe' },
  'linux-amd64': { name: 'Ubuntu', arch: 'x64', ext: '.deb' },
  'android-arm64': { name: 'Android', arch: 'ARM64', ext: '.apk' },
  ios: { name: 'iOS', arch: 'App Store / TestFlight', ext: '' },
} as const

export type Target = keyof typeof platforms

export interface Manifest {
  product: string
  target: Target
  version: string
  notes?: string
  size: number
  store?: string
  signature: string
}

export interface Release {
  live: boolean
  manifest: Manifest
  published: string
}

export const states = {
  connected: '已连接',
  waiting: '待配对',
  paired: '待接入',
  reconnecting: '重连中',
} as const

export type SessionState = keyof typeof states

export interface Traffic {
  toViewer: number
  toHost: number
}

export interface Session extends Traffic {
  id: string
  state: SessionState
  reconnects?: number
  created: string
  expires: string
}

export interface DingTalk {
  enabled: boolean
  corpId: string
  clientId: string
  hasClientSecret: boolean
  publicUrl: string
  configured: boolean
  callback: string
  online: number
  recent: number
  revision: string
}

export interface LoginChange extends Pick<DingTalk, 'enabled' | 'corpId' | 'revision'> {
  kind: 'dingtalk'
  clientId?: string
  clientSecret?: string
  publicUrl?: string
}

export const permissions = {
  enabled: '允许连接', control: '键鼠控制', clipboard: '文本剪贴板',
  files: '文件传输', sound: '系统声音', unattended: '允许心跳续期',
} as const

export type Rights = Record<keyof typeof permissions, boolean>
export interface Binding {
  id: string
  host: string
  viewer: string
  hostOnline: boolean
  viewerOnline: boolean
  created: string
  revision: number
  rights: Rights
}

export interface Directory {
  devices: Binding[]
  boundOnly: boolean
  revision: number
}

export type AccessChange =
  | { kind: 'access'; revision: number; boundOnly: boolean }
  | { kind: 'policy' | 'revoke'; device: Binding }

export interface AuditEvent {
  id: number
  at: string
  action: string
  actor: string
  tag?: string
  binding?: string
  room?: string
  reported?: boolean
  rights?: Rights
  hours?: number
  release?: string
}

export interface HistoryPage {
  events: AuditEvent[]
  limit: number
  writeError: boolean
}

export interface Overview extends Traffic {
  directory?: Directory
  audit?: HistoryPage
  dingtalk: DingTalk
  adminExpiresAt: string
  started: string
  now: string
  version: string
  keyID: string
  sessions: Session[]
  releases: Release[]
}

export type Removal =
  | { kind: 'end'; id: string }
  | { kind: 'withdraw'; target: Target; version: string }

export type UploadProgress =
  | { phase: 'transfer'; sent: number; total?: number }
  | { phase: 'verify' }

export interface PublishJob {
  kind: 'publish'
  files: FormData
  signal: AbortSignal
  progress: (state: UploadProgress) => void
}

export type Command =
  | AccessChange
  | LoginChange
  | Removal
  | { kind: 'login'; key: string }
  | { kind: 'logout' }
  | PublishJob

export function sessionLabel(id: string) {
  return id.slice(0, 8).toUpperCase()
}

const dateFormat = new Intl.DateTimeFormat('zh-CN', {
  month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false,
})

export const when = (stamp: string) => dateFormat.format(new Date(stamp))

export function bytes(value: number) {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB', 'EiB']
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    unit++
    value /= 1024
  }
  return value.toLocaleString('zh-CN', { maximumFractionDigits: unit ? 1 : 0 }) + ' ' + units[unit]
}

export function uptime({ now, started }: Overview) {
  const minutes = Math.floor((Date.parse(now) - Date.parse(started)) / 60_000)
  if (minutes < 1) return '不到 1 分钟'
  if (minutes < 60) return minutes + ' 分钟'
  if (minutes < 1440) return Math.floor(minutes / 60) + ' 小时 ' + minutes % 60 + ' 分钟'
  return Math.floor(minutes / 1440) + ' 天 ' + Math.floor(minutes / 60) % 24 + ' 小时'
}
