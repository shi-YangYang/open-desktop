import { useEffect, useEffectEvent, useImperativeHandle, useLayoutEffect, useRef, useState, type Ref } from 'react'
import { Confirmation, invalidMessage, message, Message } from '@ui'
import type { ControlHandle } from './Control'
import { command } from './native'

export type Device = {
  id: string; number?: string; host: string; viewer: string; role: 'host' | 'viewer' | 'share'; sharing?: boolean
  accountJoin?: boolean; needsPassword?: boolean
  hostOnline: boolean; viewerOnline: boolean; connected?: boolean; hostLocked?: boolean
  request?: string; verified?: boolean; needsCode?: boolean; canReturn?: boolean
  trustedUntil?: number; renewable?: boolean
  rights: Record<'enabled' | 'control' | 'clipboard' | 'files' | 'sound' | 'unattended', boolean>
}
type Operation = 'disconnect' | 'code' | 'forget' | 'accept' | 'decline' | 'verified' | 'automatic'
type Act = (op: Operation, row: Device, options?: object) => void
type Code = { row: Device; value?: string }
export type DeviceHandle = { connect: (id: string) => void }
const expiry = new Intl.DateTimeFormat('zh-CN', { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false })
const host = (d: Device) => d.role === 'host'
const nameOf = (d: Device) => host(d) ? d.viewer : d.host
const online = (d: Device) => host(d) ? d.viewerOnline : d.hostOnline
const available = (d: Device) => d.role === 'share' || d.rights.enabled
export const sharing = (d: Device) => !host(d) && d.sharing && available(d) && d.hostOnline && !d.connected && !d.hostLocked
export const accountShare = (d: Device) => sharing(d) && d.accountJoin && !d.needsPassword && !d.needsCode && (d.role !== 'share' || !!d.number)
const trusted = (d: Device) => host(d) && (d.trustedUntil ?? 0) * 1000 > Date.now()
const verified = (d: Device) => d.verified && d.rights.unattended
const incoming = (d: Device) => host(d) && !!d.request && d.rights.enabled
const pending = (d: Device) => incoming(d) && !trusted(d) && !verified(d)

function CodeDialog({ code: { row, value }, close, open }: { code: Code; close: () => void; open: ControlHandle['open'] }) {
  const dialog = useRef<HTMLDialogElement>(null)
  useLayoutEffect(() => {
    const node = dialog.current!
    node.showModal()
    const timer = value ? setTimeout(() => node.close(), 300000) : undefined
    return () => { clearTimeout(timer); node.close() }
  }, [value])
  return <dialog id="device-code" ref={dialog} aria-labelledby="code-title" onClose={close}>
    <form onSubmit={e => {
      e.preventDefault()
      if (value) return
      const code = String(new FormData(e.currentTarget).get('code'))
      close()
      open({ device: row.id, code }, row.host)
    }}>
      <h2 id="code-title">{value ? '设备验证码' : `连接「${row.host}」`}</h2>
      <p id="code-hint">{value ? `仅限「${row.viewer}」，5 分钟内可用一次。` : '在被控电脑的设备列表中查看验证码。'}</p>
      {value ? <output id="code-value">{value}</output> :
        <input name="code" id="code-entry" aria-label="设备验证码" type="password" inputMode="numeric"
          autoComplete="one-time-code" maxLength={8} pattern="[0-9]{8}" placeholder="8 位设备验证码"
          onInvalid={invalidMessage('请输入 8 位设备验证码。')} required />}
      <div className="tools">
        <button type="button" id="code-cancel" className="text" onClick={close}>{value ? '关闭' : '取消'}</button>
        {!value && <button type="submit" id="code-connect">连接</button>}
      </div>
    </form>
  </dialog>
}

function Row({ row, busy, locked, canView, act, connect, forget }: {
  row: Device; busy: boolean; locked: boolean; canView: boolean; act: Act; connect: () => void; forget: () => void
}) {
  const { control, clipboard, files, unattended: reconnect } = row.rights
  const enabled = available(row)
  const shared = sharing(row)
  const [sound, setSound] = useState(false)
  const returning = host(row) ? trusted(row) : row.canReturn
  const bits = [!enabled ? '已停用' : row.connected ? '已连接' : row.hostLocked ? '已锁屏，解锁后可连接' : shared ? '共享中' : online(row) ? '在线' : '离线']
  if (shared && row.number) bits.push(row.number.replace(/(\d{3})(\d{3})(\d{3})/, '$1 $2 $3'))
  if (enabled && row.role !== 'share' && !control) bits.push('仅查看')
  if (enabled && returning && host(row) && !row.renewable) bits.push('固定期限')
  const grants = [clipboard && '同步新复制的文本', files && '自动接收文件'].filter(Boolean)
  return <article className={row.connected || row.request ? 'priority' : shared ? 'sharing' : ''}>
    <svg className="icon" aria-hidden><use href={host(row) ? '#devices-icon' : '#monitor'} /></svg>
    <h3 title={nameOf(row) + ' · ' + (!host(row) && row.number || row.id.slice(0, 8))}>{nameOf(row)}</h3>
    <span className={'device-status' + (enabled && (online(row) || row.connected) ? ' online' : '')}
      title={trusted(row) ? '免验证码至 ' + expiry.format(row.trustedUntil! * 1000) : undefined}>{bits.join(' · ')}</span>
    <div className="tools">
      {!host(row) && !row.connected && <button disabled={busy || !enabled || !online(row) || row.hostLocked || !canView} onClick={connect}>连接</button>}
      {returning || row.hostLocked || row.connected
        ? <button className="light disconnect" title="结束当前连接并撤销此次续期" disabled={busy} onClick={() => act('disconnect', row)}>断开连接</button>
        : host(row) && enabled && row.needsCode && !row.request &&
          <button className="light" disabled={busy || locked} onClick={() => act('code', row)}>查看验证码</button>}
      {row.role !== 'share' && <button className="text forget" disabled={busy} title="解除绑定" aria-label="解除绑定" onClick={forget}>
        <svg className="icon" aria-hidden><use href="#unlink" /></svg>
      </button>}
      {pending(row) && <>
        <button className="light" disabled={busy} onClick={() => act('decline', row)}>拒绝</button>
        <button disabled={busy || locked} onClick={() => act('accept', row, { reconnect, clipboard, files, sound: sound && row.rights.sound })}>同意连接</button>
      </>}
    </div>
    {pending(row) && <>
      <p>{control ? '请求查看桌面并控制键鼠。' : '请求查看桌面。'}{reconnect && '连接后 24 小时内免验证码。'}
        {!!grants.length && grants.join('，') + '。'}</p>
      {row.rights.sound && <label className="policy-row share-sound">共享系统声音（不含麦克风）
        <input type="checkbox" role="switch" className="policy-switch" checked={sound} onChange={e => setSound(e.target.checked)} /></label>}
    </>}
  </article>
}

export function Devices({ ref, rows, setRows, local, visible, locked, canView, open, choose, home, waiting, refresh }: {
  ref: Ref<DeviceHandle>
  rows: Device[]; setRows: (rows: Device[]) => void
  local: { name: string; retrying: boolean; sharing: boolean }
  visible: boolean; locked: boolean; canView: boolean; open: ControlHandle['open']; choose: ControlHandle['choose']
  home: () => void; waiting: (pending: boolean) => void; refresh: () => Promise<void>
}) {
  const [error, setError] = useState('')
  const [code, setCode] = useState<Code>()
  const [forget, setForget] = useState<Device>()
  const [busy, setBusy] = useState(false)
  const [search, setSearch] = useState('')
  const [role, setRole] = useState('')
  const [onlineOnly, setOnline] = useState(false)
  const generation = useRef(0)
  const changing = useRef(false)
  const loading = useRef<{ connect?: string } | null>(null)
  const query = search.trim().toLowerCase()
  const filtering = !!query || onlineOnly || !!role
  const showLocal = !role && (!onlineOnly || !local.retrying) && (local.name.toLowerCase() + ' 本机').includes(query)
  const shown = rows.filter(row => row.connected || row.request ||
    ((!onlineOnly || online(row) && available(row)) && (!role || (host(row) ? 'host' : 'viewer') === role) &&
     (!query || nameOf(row).toLowerCase().includes(query) || row.id.toLowerCase().includes(query) || (!host(row) && row.number?.includes(query.replace(/ /g, ''))))))

  useEffect(() => { waiting(rows.some(pending)) }, [rows, waiting])
  useEffect(() => {
    if (!visible || (code?.value ? locked : !canView)) setCode(undefined)
    if (!visible) {
      setForget(undefined)
      setSearch('')
      setRole('')
      setOnline(false)
    }
  }, [visible, locked, canView, code])

  async function act(op: Operation, row: Device, options = {}) {
    if (changing.current) return
    changing.current = true
    const stamp = ++generation.current
    setBusy(true)
    const automatic = op === 'automatic' || op === 'verified'
    try {
      const result = await command<{ code?: string }>('devices', { op, id: row.id, request: row.request, options })
      if (stamp !== generation.current) return
      if (op === 'code' && result.code) setCode({ row, value: result.code })
      if (op === 'accept' || automatic) home()
      if (op === 'forget') message.success('已解除绑定')
      if (op === 'disconnect') message.success('已断开连接')
      if (op === 'decline') message.info('已拒绝连接')
      await refresh()
      setError('')
    } catch (error) {
      const text = error instanceof Error ? error.message : '操作未完成，请稍后重试。'
      if (automatic) setError(text)
      else message.error(text)
    } finally {
      changing.current = false
      setBusy(false)
      if (stamp === generation.current && !automatic) await load()
    }
  }

  async function load(connect?: string) {
    if (changing.current || (connect && loading.current?.connect)) return
    const stamp = ++generation.current
    const request = loading.current = { connect }
    try {
      const list = await command<Device[]>('devices')
      if (stamp !== generation.current) return
      setRows(list)
      // The core validates the stored approval and the request again. A stale
      // row never authorizes a connection on its own.
      const auto = list.find(d => incoming(d) && (trusted(d) || verified(d)))
      if (!auto || locked) setError('')
      if (auto && !locked) {
        setCode(undefined)
        setForget(undefined)
        await act(verified(auto) ? 'verified' : 'automatic', auto)
      } else if (connect && canView) {
        const row = list.find(d => d.id === connect)
        if (!row || host(row) || row.connected || row.hostLocked || !row.hostOnline || !available(row) ||
            (!visible && !accountShare(row))) {
          message.info('这台电脑暂时无法连接。')
          return
        }
        if (row.role === 'share' && row.number && accountShare(row)) {
          open({ number:row.number, password:'', bindName:local.name }, row.host)
        } else if (row.role === 'share' || row.needsPassword) {
          if (row.number) choose(row.number)
        } else if (row.needsCode) setCode({ row })
        else open({ device: row.id }, row.host)
      }
    } catch {
      if (stamp === generation.current) {
        setRows(rows.filter(trusted).map(row => ({ ...row, request: '', viewerOnline: false })))
        setError('暂时无法获取设备状态，正在重试。')
        if (connect && !visible) message.info('暂时无法获取设备状态，正在重试。')
      }
    } finally {
      // A superseded poll cannot clear the guard of a newer connection request.
      if (loading.current === request) loading.current = null
    }
  }

  useImperativeHandle(ref, () => ({ connect: load }))
  const tick = useEffectEvent(() => { if (!loading.current) void load() })
  useEffect(() => {
    tick()
    const interval = setInterval(tick, 6000)
    window.addEventListener('online', tick)
    return () => {
      clearInterval(interval)
      window.removeEventListener('online', tick)
      generation.current++
      loading.current = null
    }
  }, [visible])

  return <section id="device" aria-labelledby="device-tab" hidden={!visible}>
    <Message type="error">{visible ? error : ''}</Message>
    <div className="tools" id="device-filters" hidden={!rows.length && !filtering}>
      <input type="search" id="device-search" aria-label="搜索设备名或编号" placeholder="搜索设备名或编号" maxLength={64}
        autoComplete="off" value={search} onChange={e => setSearch(e.target.value)} />
      <select id="device-role" aria-label="连接方向" value={role} onChange={e => setRole(e.target.value)}>
        <option value="">全部方向</option><option value="viewer">我连接的电脑</option><option value="host">连接本机的设备</option>
      </select>
      <label className="checkline"><input type="checkbox" id="device-online" checked={onlineOnly} onChange={e => setOnline(e.target.checked)} />仅在线</label>
      <button className="text" id="device-clear" hidden={!filtering}
        onClick={() => { setSearch(''); setRole(''); setOnline(false) }}>重置</button>
    </div>
    <div id="device-list">
      {showLocal && <article className="local-device">
        <svg className="icon" aria-hidden><use href="#monitor" /></svg>
        <h3>{local.name}<span>本机</span></h3>
        <span className={local.retrying ? 'device-status' : 'device-status online'}>
          {local.retrying ? '正在重连' : local.sharing ? '共享中' : '在线'}
        </span>
      </article>}
      {shown.map(row => <Row key={row.id + (row.request || '')} row={row} act={act} locked={locked} canView={canView}
        busy={busy} connect={() => load(row.id)} forget={() => setForget(row)} />)}
    </div>
    {!showLocal && !shown.length && <p id="device-empty" role="status">{error ? '正在重试…' : '没有匹配的设备'}</p>}
    {code && <CodeDialog code={code} close={() => setCode(undefined)} open={open} />}
    {forget && <Confirmation title={`解除与「${nameOf(forget)}」的绑定？`} busy={busy} error="" confirm="解除绑定" danger
      close={() => setForget(undefined)} proceed={() => { void act('forget', forget); setForget(undefined) }}>
      <p>再次连接需要重新配对。</p>
    </Confirmation>}
  </section>
}
