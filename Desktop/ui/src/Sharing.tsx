import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { invalidMessage, message, Message } from '@ui'
import { command, desktop } from './native'
import { setupHostTools } from './transfer'
import type { Snapshot } from './useSession'

export type Computer = { name: string; placeholder: string; setName: (name: string) => void }
type Display = { id: string; label: string; active: boolean }

export function Displays({ visible, value, select }: { visible: boolean; value: string; select: (d: Display | undefined) => void }) {
  const [rows, setRows] = useState<Display[]>()
  useEffect(() => {
    if (!visible) return
    const scan = new AbortController()
    command<Display[]>('virtual', undefined, scan.signal).then(list => {
      setRows(list)
    }).catch(() => { if (!scan.signal.aborted) message.error('无法读取显示配置，请检查驱动后重新打开设置。') })
    return () => scan.abort()
  }, [visible])
  return <div className="settings-group" id="host-settings">
    <div className="head"><svg className="icon" aria-hidden><use href="#monitor" /></svg><h2>本机共享</h2></div>
    <label>共享范围
      <select id="virtual-display" aria-describedby="virtual-hint" value={value} onChange={e => select(rows?.find(d => d.id === e.target.value))}>
        <option value="">显示器与窗口</option>
        {rows?.map(d => <option value={d.id} key={d.id}>{d.label}{d.active ? '' : '（临时启用）'}</option>)}
        {value && !rows?.some(d => d.id === value) && <option value={value}>已选虚拟屏不可用</option>}
      </select>
    </label>
    <small id="virtual-hint">{rows && !rows.length && !value ? '未检测到虚拟屏。安装虚拟显示驱动后，可在这里选择独立屏幕。' :
        '选择虚拟屏后，仅共享该屏，不会自动切换到实体屏。'}</small>
  </div>
}

const passwordInput = {
  type: 'password', inputMode: 'numeric', autoComplete: 'off', pattern: '[0-9]{4,8}',
  onInvalid: invalidMessage('请输入 4～8 位数字连接密码。'),
} as const

function Invite({ data, refresh }: { data: Snapshot; refresh: () => Promise<void> }) {
  const [editing, setEditing] = useState(false)
  const [busy, setBusy] = useState(false)
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [])
  const seconds = Math.ceil((data.expires - now) / 1000)
  if (seconds <= 0) return null
  const digits = (n: number) => String(n).padStart(2, '0')
  async function copyLink() {
    if (Date.now() >= data.expires) return
    try {
      await command('copy-invite', {})
      message.success('配对链接已复制')
    } catch { message.error('复制失败，请重试。') }
  }
  async function changePassword(password: string) {
    if (busy || Date.now() >= data.expires) return
    setBusy(true)
    try {
      await command('share-password', { invitation: data.invitation, password })
      setEditing(false)
    } catch (error) {
      message.error(error instanceof Error ? error.message : '更换密码失败，请重试。')
    } finally {
      await refresh()
      setBusy(false)
    }
  }
  return <div id="invite">
    <div className="invite-details">
      <div className="invite-heading">
        <span>设备代码</span>
        <span id="remaining" role="timer" data-short={seconds <= 30 ? '' : undefined}>{digits(Math.floor(seconds / 3600))}:{digits(Math.floor(seconds / 60) % 60)}:{digits(seconds % 60)} 后刷新</span>
      </div>
      <strong id="host-number">{data.number?.match(/.{3}/g)?.join(' ')}</strong>
      <span>连接密码</span>
      {editing ? <form className="invite-password" onSubmit={event => {
        event.preventDefault()
        void changePassword(String(new FormData(event.currentTarget).get('password')))
      }}>
        <input {...passwordInput} autoFocus name="password" aria-label="新连接密码" placeholder="4～8 位数字" required />
        <button className="text" disabled={busy}>保存</button>
        <button className="text" type="button" disabled={busy} onClick={() => setEditing(false)}>取消</button>
      </form> : <div className="invite-password">
        <strong id="current-password">{data.password}</strong>
        <button className="text" disabled={busy} onClick={() => void changePassword('')}>换一个</button>
        <button className="text" disabled={busy} onClick={() => setEditing(true)}>自定义</button>
      </div>}
    </div>
    <div className="invite-qr">
      {data.qr && <img id="qr" alt="扫码连接本机" width="146" height="146" src={data.qr} />}
      <button id="copy" className="text" onClick={copyLink}>复制配对链接</button>
    </div>
  </div>
}

type Props = {
  data?: Snapshot
  server: string
  signedIn: boolean
  offline: boolean
  computer: Computer
  display?: Display
  refresh: () => Promise<void>
  pinned: boolean
  starting: boolean
  setStarting: (value: boolean) => void
}

export function Sharing({ data, server, signedIn, offline, computer, display, refresh, pinned, starting, setStarting }: Props) {
  const permissions = useRef<HTMLDialogElement>(null)
  const files = useRef<HTMLInputElement>(null)
  const clipboard = useRef<HTMLInputElement>(null)
  const [pending, setPending] = useState('')
  const [activation, setActivation] = useState<'code' | 'owner'>()
  const password = useRef<HTMLInputElement>(null)
  const credential = useRef<HTMLInputElement>(null)
  const active = !!data?.active
  const indicator = pinned && active && data?.indicator
  const hide = active || !!data?.installed
  const status = data?.status || '尚未共享'
  const binding = active ? data?.binding || '' : ''
  const bindingPending = binding === '正在等待另一端确认绑定…'
  const tools = useRef<ReturnType<typeof setupHostTools> | null>(null)
  useEffect(() => {
    const target = tools.current = setupHostTools()
    return () => target('')
  }, [])
  useEffect(() => { tools.current?.(data?.side ?? '') }, [data?.side])
  useEffect(() => {
    if (hide) permissions.current?.close()
  }, [hide])

  useEffect(() => {
    if (data?.viewers) {
      if (password.current) password.current.value = ''
      if (credential.current) credential.current.value = ''
    }
  }, [data?.viewers])

  async function change(op: string, body?: object) {
    if (pending && op !== 'stop') return
    if (op === 'start') setStarting(true)
    setPending(op)
    try {
      const response = await desktop(op, { method: 'POST', body: JSON.stringify(body ?? {}) })
      if (!response.ok) {
        const info = await response.json().catch(() => null)
        if (info?.activation === 'code' || info?.activation === 'owner') {
          if (activation) message.error('首次接入凭据无效或已过期，请重新获取。')
          setActivation(info.activation)
          if (credential.current) credential.current.value = ''
          requestAnimationFrame(() => credential.current?.focus())
        } else if (info?.error) message.error(info.error)
        else throw Error()
      } else if (op === 'start') {
        if (password.current) password.current.value = ''
        setActivation(undefined)
      }
    } catch {
      message.error(op === 'start' ? '未能确认开启共享，请查看当前状态。' : op === 'stop' ? '未能确认停止共享，请重试或关闭程序。' : '授权未能撤销，请重试或停止共享。')
    } finally {
      await refresh()
      if (op === 'start') setStarting(false)
      setPending(last => last === op ? '' : last)
    }
  }
  return <section id="sharing" aria-labelledby="host-title">
    <header className="launch-heading">
      <h2 id="host-title">共享本机</h2>
      <small id="state" role="status" data-live={active ? '' : undefined}>
        {offline ? '无法确认共享状态' : data?.installed ? `已更新至 v${data.installed}，请关闭程序并重新打开。` : active ? status : '尚未共享'}
      </small>
      <button id="edit-permissions" className="text" type="button" aria-haspopup="dialog" aria-controls="permissions"
        hidden={hide} onClick={() => permissions.current?.showModal()}>
        <svg className="icon" aria-hidden><use href="#options" /></svg>共享权限
      </button>
      <button id="stop" hidden={!active || !!indicator} disabled={pending === 'stop'} onClick={() => change('stop')}>停止共享</button>
    </header>
    {indicator && createPortal(<div className="pinned-bar" role="status">
      <strong>{indicator}</strong><time>{data.elapsed}</time>
      <button disabled={pending === 'stop'} onClick={() => change('stop')}>停止共享</button>
    </div>, document.body)}
    <dialog ref={permissions} id="permissions" aria-labelledby="permission-title">
      <form method="dialog">
        <h2 id="permission-title">共享权限</h2>
        <p id="share-note">{signedIn && '共享时，同一钉钉账号可直接连接，其他账号需输入连接密码。'}配对后对方可查看屏幕并操作键鼠。</p>
        <label className="checkline"><input ref={files} id="allow-files" type="checkbox" defaultChecked />传输文件（自动接收）</label>
        <label className="checkline"><input ref={clipboard} id="allow-clipboard" type="checkbox" defaultChecked />同步新复制的文本</label>
        <button>完成</button>
      </form>
    </dialog>
    <form id="pair" hidden={hide} onSubmit={event => {
      event.preventDefault()
      if (starting || hide) return
      const form = event.currentTarget
      const sound = form.querySelector<HTMLInputElement>('#allow-sound')!
      const reconnect = form.querySelector<HTMLInputElement>('#host-bind')!.checked
      const hostName = computer.name.trim() || computer.placeholder
      void change('start', { server, password: password.current?.value, activation: credential.current?.value,
        hostName, bindName: reconnect ? hostName : '',
        options: { reconnect, clipboard: clipboard.current?.checked, files: files.current?.checked, sound: sound.checked, virtual: display?.id || '' } })
      sound.checked = false
    }}>
      {display && <small id="share-range">仅共享：{display.label}</small>}
      {activation && <label className="activation">
        {activation === 'code' ? '首次激活本机' : '首次接入凭据'}
        <input key={activation} ref={credential} id="activation" type="password" autoComplete="off" required
          inputMode={activation === 'code' ? 'numeric' : 'text'} pattern={activation === 'code' ? '[0-9]{8}' : undefined}
          placeholder={activation === 'code' ? '输入管理后台「设备权限」生成的 8 位激活码' : '请管理员在本机输入接入凭据'} />
      </label>}
      <div className="launch-entry">
        <div className="host-fields">
          <label><span><svg className="icon" aria-hidden><use href="#monitor" /></svg>本机名称</span>
            <input id="host-name" maxLength={32} autoComplete="off" placeholder={computer.placeholder} value={computer.name} onChange={e => computer.setName(e.target.value)} /></label>
          <label><span><svg className="icon" aria-hidden><use href="#lock" /></svg>{signedIn ? '其他账号的连接密码' : '连接密码 · 4～8 位数字'}</span>
            <input ref={password} {...passwordInput} id="host-password" placeholder="留空沿用，首次自动生成" title="留空沿用当前密码，或输入 4～8 位数字" /></label>
        </div>
        <button id="start" disabled={starting || offline || !!data?.viewers} aria-describedby="share-note">{starting ? '正在开启…' : '开启共享'}</button>
      </div>
      <div className="launch-options">
        <label className="policy-row">{signedIn ? '同账号允许 24 小时重连' : '24小时免验证'}<input id="host-bind" type="checkbox" role="switch" className="policy-switch" defaultChecked /></label>
        <label className="policy-row">共享系统声音<input type="checkbox" role="switch" className="policy-switch" id="allow-sound" /></label>
      </div>
    </form>
    <div id="active" hidden={!active}>
      <p id="bind-state" role="status">{bindingPending && binding}</p>
      {!offline && data?.link && <Invite key={data.invitation} data={data} refresh={refresh} />}
      <div id="host-tools" hidden />
      <button id="sound-stop" className="light" hidden={!data?.sound} onClick={() => change('sound-stop')}>
        {data?.playing ? '正在共享系统声音 · 立即关闭' : '撤销系统声音授权'}</button>
      <button id="clip-stop" className="light" hidden={!data?.clipboard} onClick={() => change('clip-stop')}>关闭本次文本剪贴板同步</button>
    </div>
    <Message type={status === '已停止共享' ? 'info' : 'warning'}>{!hide && status !== '尚未共享' ? status : ''}</Message>
    <Message type={binding.startsWith('本次未绑定') || binding.includes('未开启') ? 'warning' : 'success'}>{bindingPending ? '' : binding}</Message>
  </section>
}
