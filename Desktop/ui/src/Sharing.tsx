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

function Invite({ data }: { data: Snapshot }) {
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
  return <div id="invite">
    {data.qr && <img id="qr" alt="一次性配对码" width="182" height="182" src={data.qr} />}
    <div><h3>用控制端扫码配对</h3>
      <span id="remaining" role="timer" data-short={seconds <= 30 ? '' : undefined}>剩余 {digits(Math.floor(seconds / 60))}:{digits(seconds % 60)}</span>
      <p>也可以粘贴一次性链接。链接包含密钥，请勿转发。</p>
      <button id="copy" className="light" onClick={copyLink}>复制配对链接</button>
    </div>
  </div>
}

type Props = {
  data?: Snapshot
  server: string
  offline: boolean
  computer: Computer
  display?: Display
  refresh: () => Promise<void>
  pinned: boolean
  starting: boolean
  setStarting: (value: boolean) => void
}

export function Sharing({ data, server, offline, computer, display, refresh, pinned, starting, setStarting }: Props) {
  const permissions = useRef<HTMLDialogElement>(null)
  const files = useRef<HTMLInputElement>(null)
  const clipboard = useRef<HTMLInputElement>(null)
  const [pending, setPending] = useState('')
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
    if (hide) {
      permissions.current?.close()
      for (const id of ['secret', 'control-link']) (document.getElementById(id) as HTMLInputElement).value = ''
    }
  }, [hide])

  async function change(op: string, body?: object) {
    if (pending && op !== 'stop') return
    if (op === 'start') setStarting(true)
    setPending(op)
    try {
      const response = await desktop(op, { method: 'POST', body: JSON.stringify(body ?? {}) })
      if (!response.ok) {
        const info = await response.json().catch(() => null)
        if (info?.error) message.error(info.error)
        else throw Error()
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
        <p id="share-note">配对后对方可查看屏幕并操作键鼠。</p>
        <label className="checkline"><input ref={files} id="allow-files" type="checkbox" defaultChecked />传输文件（逐个确认）</label>
        <label className="checkline"><input ref={clipboard} id="allow-clipboard" type="checkbox" defaultChecked />同步新复制的文本</label>
        <button>完成</button>
      </form>
    </dialog>
    <form id="pair" hidden={hide} onSubmit={event => {
      event.preventDefault()
      if (starting || hide) return
      const form = event.currentTarget
      const key = form.querySelector<HTMLInputElement>('#secret')!
      const sound = form.querySelector<HTMLInputElement>('#allow-sound')!
      const reconnect = form.querySelector<HTMLInputElement>('#host-bind')!.checked
      void change('start', { server, key: key.value, bindName: reconnect ? computer.name.trim() || computer.placeholder : '',
        options: { reconnect, clipboard: clipboard.current?.checked, files: files.current?.checked, sound: sound.checked, virtual: display?.id || '' } })
      key.value = ''
      sound.checked = false
    }}>
      {display && <small id="share-range">仅共享：{display.label}</small>}
      <div className="launch-entry">
        <div className="host-fields">
          <label><span><svg className="icon" aria-hidden><use href="#monitor" /></svg>本机名称</span>
            <input id="host-name" maxLength={32} autoComplete="off" placeholder={computer.placeholder} value={computer.name} onChange={e => computer.setName(e.target.value)} /></label>
          <label><span><svg className="icon" aria-hidden><use href="#lock" /></svg>中转密钥</span>
            <input id="secret" type="password" onInvalid={invalidMessage('请输入至少 4 位中转密钥。')}
              placeholder="输入4～8位数字密码" autoComplete="off" minLength={4} required /></label>
        </div>
        <button id="start" disabled={starting || offline || !!data?.viewers} aria-describedby="share-note">{starting ? '正在开启…' : '开启共享'}</button>
      </div>
      <div className="launch-options">
        <label className="policy-row">24小时免验证<input id="host-bind" type="checkbox" role="switch" className="policy-switch" defaultChecked /></label>
        <label className="policy-row">共享系统声音<input type="checkbox" role="switch" className="policy-switch" id="allow-sound" /></label>
      </div>
    </form>
    <div id="active" hidden={!active}>
      <p id="bind-state" role="status">{bindingPending && binding}</p>
      {!offline && data?.link && <Invite key={data.link} data={data} />}
      <div id="host-tools" hidden />
      <button id="sound-stop" className="light" hidden={!data?.sound} onClick={() => change('sound-stop')}>
        {data?.playing ? '正在共享系统声音 · 立即关闭' : '撤销系统声音授权'}</button>
      <button id="clip-stop" className="light" hidden={!data?.clipboard} onClick={() => change('clip-stop')}>关闭本次文本剪贴板同步</button>
    </div>
    <Message type={status === '已停止共享' ? 'info' : 'warning'}>{!hide && status !== '尚未共享' ? status : ''}</Message>
    <Message type={binding.startsWith('本次未绑定') || binding.includes('未开启') ? 'warning' : 'success'}>{bindingPending ? '' : binding}</Message>
  </section>
}
