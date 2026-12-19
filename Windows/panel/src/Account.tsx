import { ArrowRight, KeyRound, Server, UserRoundCheck } from 'lucide-react'
import { createPortal } from 'react-dom'
import { createRoot } from 'react-dom/client'
import { Button, Message } from '@ui'
import { Updates, type UpdateProps } from './Updates'

type Account = {
  phase: 'server' | 'login' | 'confirm' | 'ready'
  fixed: boolean
  server: string
  authenticated: boolean
  retrying: boolean
  expiresAt: number
  confirmExpiresAt: number
  error: string
}
type Action = (op: 'connect' | 'confirm' | 'login' | 'cancel' | 'logout', value?: string) => void
type Access = { account: Account; action: Action; busy: boolean }

const expiry = new Intl.DateTimeFormat('zh-CN', {
  month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false,
})

function Login({ account, action, busy, offline }: Access & { offline: boolean }) {
  const { phase, fixed, server, confirmExpiresAt } = account
  const manual = phase === 'server' && !fixed
  const deadline = confirmExpiresAt ? new Date(confirmExpiresAt * 1000).toLocaleTimeString('zh-CN', { hour12: false }) : ''
  const Icon = phase === 'confirm' ? KeyRound : phase === 'login' ? UserRoundCheck : Server
  const hint = phase === 'login' ? '使用所属企业的钉钉账号登录。' :
    phase === 'confirm' ? `请输入浏览器显示的 8 位确认码。${deadline ? `请在 ${deadline} 前确认。` : ''}` :
    manual ? '输入 HTTPS 中转地址，连接你的远程桌面。' : server

  return (
    <form id="access" className="access-form" onSubmit={event => {
      event.preventDefault()
      const form = event.currentTarget
      const data = new FormData(form)
      if (phase === 'server') action('connect', manual ? String(data.get('server')).trim() : server)
      if (phase === 'login') action('login')
      if (phase === 'confirm') {
        action('confirm', String(data.get('pin')).trim())
        form.reset()
      }
    }}>
      <div className="access-icon"><Icon size={27} aria-hidden /></div>
      <h1>{phase === 'login' ? '钉钉登录' : phase === 'confirm' ? '确认登录' : '连接服务'}</h1>
      <p>{hint}</p>
      {manual && <label htmlFor="origin">中转服务器</label>}
      {manual && <input id="origin" name="server" aria-label="中转服务器" type="url" defaultValue={server}
        placeholder="https://desk.example.org" autoComplete="off" required />}
      {phase === 'confirm' && <label htmlFor="pin">登录确认码</label>}
      {phase === 'confirm' && <input id="pin" name="pin" aria-label="登录确认码" inputMode="numeric"
        autoComplete="one-time-code" placeholder="8 位确认码" pattern="[0-9]{8}" maxLength={8} required />}
      <Button type="submit" variant="primary" id="continue" busy={busy}>
        {phase === 'login' ? '使用钉钉登录' : phase === 'confirm' ? '确认登录' : fixed ? '重新连接' : '继续'}
        {!busy && <ArrowRight aria-hidden size={18} />}
      </Button>
      {phase === 'confirm' && <Button disabled={busy} onClick={() => action('cancel')}>重新授权</Button>}
      {!fixed && phase !== 'server' &&
        <Button variant="ghost" disabled={busy} onClick={() => action('logout')}>切换服务器</Button>}
      <Message type="error">{offline ? '本机服务暂时无响应，正在重试。' : account.error}</Message>
    </form>
  )
}

function Settings({ account, action, busy, active, installed, ...updates }: Access & UpdateProps & {
  active: boolean; installed: string
}) {
  const { authenticated, fixed, server, expiresAt, retrying } = account
  const status = retrying
    ? authenticated ? '续期暂未成功，正在重试' : '连接服务中断，正在重试'
    : authenticated ? '已通过钉钉验证' : '未要求企业登录'
  return (
    <>
      <div className="settings-group">
        <div className="head">
          <svg className="icon" aria-hidden="true"><use href="#badge" /></svg>
          <div><h2>登录与服务</h2><small id="sign-in-status">{status}</small></div>
        </div>
        {authenticated && expiresAt > 0 && <small>登录有效至 {expiry.format(expiresAt * 1000)}</small>}
        <div id="endpoint">{server}</div>
        {!active && (!fixed || authenticated) &&
          <Button id="logout" disabled={busy || updates.downloading} onClick={() => action('logout')}>
            {authenticated ? '退出登录' : '切换服务器'}
          </Button>}
      </div>
      {!installed && <Updates {...updates} />}
    </>
  )
}

const access = createRoot(document.getElementById('account')!)
const settings = document.getElementById('account-settings')!
const error = createRoot(document.getElementById('error')!)

export function showStartup(offline: boolean) {
  access.render(<p id="startup" role="status">{offline ? '本机服务暂时无响应，正在重试。' : '正在读取服务配置…'}</p>)
}

export function shareError(message: string) {
  error.render(<Message type="error">{message}</Message>)
}

export function renderAccount({ account, action, busy, offline, ...updates }: Access & UpdateProps & {
  offline: boolean; active: boolean; installed: string
}) {
  access.render(account.phase === 'ready'
    ? createPortal(<Settings key={account.server} account={account} action={action} busy={busy} {...updates} />, settings)
    : <Login account={account} action={action} busy={busy} offline={offline} />)
}
