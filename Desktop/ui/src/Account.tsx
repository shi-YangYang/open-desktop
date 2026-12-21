import { ArrowRight, Server, UserRoundCheck } from 'lucide-react'
import { Button, invalidMessage, Message, Spinner } from '@ui'
import { Updates, type UpdateProps } from './Updates'

export type Account = {
  phase: 'server' | 'login' | 'authorizing' | 'ready'
  fixed: boolean
  server: string
  authenticated: boolean
  viaDingTalk?: boolean
  retrying: boolean
  expiresAt: number
  error: string
}
export type Action = (op: 'connect' | 'login' | 'browser' | 'cancel' | 'logout', value?: string) => void
type Access = { account: Account; action: Action; busy: boolean }

const expiry = new Intl.DateTimeFormat('zh-CN', {
  month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false,
})

export function Login({ account, action, busy }: Access) {
  const { phase, fixed, server } = account
  const manual = phase === 'server' && !fixed
  const waiting = phase === 'authorizing'
  const Icon = phase === 'server' ? Server : UserRoundCheck
  const hint = waiting ? (account.viaDingTalk ? '请在钉钉中完成授权。' : '请在浏览器中完成钉钉授权。') :
    phase === 'login' ? '使用所属企业的钉钉账号登录。' :
    manual ? '输入 HTTPS 中转地址，连接你的远程桌面。' : '连接远程桌面服务'

  return (
    <form id="access" className="access-form" onSubmit={event => {
      event.preventDefault()
      if (phase === 'server') {
        const data = new FormData(event.currentTarget)
        action('connect', manual ? String(data.get('server')).trim() : server)
      } else if (phase === 'login') action('login')
    }}>
      <div className="access-icon">{waiting ? <Spinner /> : <Icon size={27} aria-hidden />}</div>
      <h1>{phase === 'server' ? '连接服务' : waiting ? '等待钉钉授权' : '钉钉登录'}</h1>
      <p role="status">{hint}</p>
      {manual && <label htmlFor="origin">中转服务器</label>}
      {manual && <input id="origin" name="server" aria-label="中转服务器" type="url" defaultValue={server}
        onInvalid={invalidMessage('请输入有效的 HTTPS 中转地址。')} placeholder="HTTPS 中转地址" autoComplete="off" required />}
      {waiting ? <>
        {account.viaDingTalk && <Button type="button" variant="ghost" disabled={busy} onClick={() => action('browser')}>改用浏览器登录</Button>}
        <Button type="button" busy={busy} onClick={() => action('cancel')}>取消登录</Button>
      </> :
        <Button type="submit" variant="primary" id="continue" busy={busy}>
          {phase === 'login' ? '使用钉钉登录' : fixed ? '重新连接' : '继续'}
          {!busy && <ArrowRight aria-hidden size={18} />}
        </Button>}
      {!fixed && phase !== 'server' &&
        <Button type="button" variant="ghost" disabled={busy} onClick={() => action('logout')}>切换服务器</Button>}
      <Message type="error">{busy ? '' : account.error}</Message>
    </form>
  )
}

export function Settings({ account, action, busy, active, installed, ...updates }: Access & UpdateProps & {
  active: boolean; installed: string
}) {
  const { authenticated, fixed, expiresAt, retrying } = account
  const status = retrying
    ? authenticated ? '续期暂未成功，正在重试' : '连接服务中断，正在重试'
    : authenticated ? '钉钉已登录' : '已连接服务'
  return (
    <>
      <div className="settings-group">
        <div className="head">
          <svg className="icon" aria-hidden="true"><use href="#badge" /></svg>
          <div><h2>登录与服务</h2><small id="sign-in-status">{status}</small></div>
        </div>
        {authenticated && expiresAt > 0 && <small>登录有效至 {expiry.format(expiresAt * 1000)}</small>}
        {!active && (!fixed || authenticated) &&
          <Button id="logout" disabled={busy || updates.downloading} onClick={() => action('logout')}>
            {authenticated ? '退出登录' : '切换服务器'}
          </Button>}
      </div>
      {!installed && <Updates {...updates} />}
    </>
  )
}
