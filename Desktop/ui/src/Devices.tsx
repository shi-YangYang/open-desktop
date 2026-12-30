import { useEffect, useEffectEvent, useImperativeHandle, useLayoutEffect, useRef, useState, type ReactNode, type Ref } from 'react'
import { createPortal } from 'react-dom'
import { Confirmation, invalidMessage, message, Message } from '@ui'
import { Ellipsis, Pencil, Star } from 'lucide-react'
import { deviceOrder, deviceSearch, displayCode, favoriteEdit, groupFilters, inCollection, lastConnection, type DeviceNote } from '../../../Shared/Directory'
import { editorKey, selectedGroup, type DeviceGroup, type GroupEdit } from '../../../Shared/Directory/editor'
import type { ControlHandle } from './Control'
import { DeviceEditor, GroupEditor } from './DeviceEditor'
import { command, commandText } from './native'

export type Device = DeviceNote & {
  id: string; number?: string; host: string; viewer: string; role: 'host' | 'viewer' | 'share' | 'saved' | 'self'; sharing?: boolean
  accountJoin?: boolean; needsPassword?: boolean
  hostOnline: boolean; viewerOnline: boolean; connected?: boolean; hostLocked?: boolean
  request?: string; verified?: boolean; needsCode?: boolean; canReturn?: boolean
  trustedUntil?: number; renewable?: boolean
  rights: Record<'enabled' | 'control' | 'clipboard' | 'files' | 'sound' | 'unattended', boolean>
}
type Operation = 'edit' | 'disconnect' | 'code' | 'forget' | 'accept' | 'decline' | 'verified' | 'automatic'
type Act = (op: Operation, row: Device, options?: object) => void
type Code = { row: Device; value?: string }
export type DeviceHandle = { connect: (id: string) => void; cancelChoice: () => void; reset: () => void }
const expiry = new Intl.DateTimeFormat('zh-CN', { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false })
const host = (d: Device) => d.role === 'host'
const bound = (d: Device) => host(d) || d.role === 'viewer'
const originalName = (d: Device) => host(d) ? d.viewer : d.host
export const nameOf = (d: Device) => d.alias || originalName(d)
const online = (d: Device) => host(d) ? d.viewerOnline : d.hostOnline
const available = (d: Device) => d.role === 'share' || d.rights.enabled
export const canConnect = (d: Device) => (d.role === 'viewer' || d.role === 'share') &&
  available(d) && d.hostOnline && !d.connected && !d.hostLocked && (d.role !== 'share' || !!(d.number && d.sharing))
export const needsPassword = (d: Device) => d.needsPassword || (d.role === 'share' && !d.accountJoin)
const sameTarget = (a: Device, b: Device) => a.id === b.id && a.role === b.role && a.bookKey === b.bookKey && a.number === b.number
export const accountShare = (d: Device) => canConnect(d) && d.sharing && d.accountJoin && !d.needsPassword && !d.needsCode
const trusted = (d: Device) => host(d) && (d.trustedUntil ?? 0) * 1000 > Date.now()
const verified = (d: Device) => d.verified && d.rights.unattended
const incoming = (d: Device) => host(d) && !!d.request && d.rights.enabled
const pending = (d: Device) => incoming(d) && !trusted(d) && !verified(d)

function CodeDialog({ code: { row, value }, close, open, bindName }: { code: Code; close: () => void; open: ControlHandle['open']; bindName: string }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const password = !value && needsPassword(row)
  const prompt = password ? '4～8 位连接密码' : '8 位设备验证码'
  useLayoutEffect(() => {
    const node = dialog.current!
    node.showModal()
    const timer = value ? setTimeout(() => node.close(), 300000) : undefined
    return () => { clearTimeout(timer); node.close() }
  }, [value])
  return createPortal(<dialog id="device-code" ref={dialog} aria-labelledby="code-title" onClose={close}>
    <form onSubmit={e => {
      e.preventDefault()
      if (value) return
      const code = String(new FormData(e.currentTarget).get('code'))
      close()
      if (row.role === 'share' && row.number) open({ number: row.number, password: code, bindName }, nameOf(row))
      else open({ device: row.id, code }, nameOf(row))
    }}>
      <h2 id="code-title">{value ? '设备验证码' : `连接「${nameOf(row)}」`}</h2>
      {!password && <p id="code-hint">{value ? `仅限「${row.viewer}」，5 分钟内可用一次。` : '在被控电脑的设备列表中查看验证码。'}</p>}
      {value ? <output id="code-value">{value}</output> :
        <input name="code" id="code-entry" aria-label={password ? '连接密码' : '设备验证码'} type="password" inputMode="numeric"
          autoComplete={password ? 'off' : 'one-time-code'} maxLength={8} pattern={password ? '[0-9]{4,8}' : '[0-9]{8}'} placeholder={prompt}
          onInvalid={invalidMessage('请输入 ' + prompt + '。')} required />}
      <div className="tools">
        <button type="button" id="code-cancel" className="text" onClick={close}>{value ? '关闭' : '取消'}</button>
        {!value && <button type="submit" id="code-connect">连接</button>}
      </div>
    </form>
  </dialog>, document.body)
}

function Favorite({ row, disabled, act }: { row: Device; disabled: boolean; act: Act }) {
  const label = row.favorite ? '取消收藏' : '收藏'
  return <button type="button" className="text favorite" aria-label={label + '：' + nameOf(row)} title={label}
    aria-pressed={!!row.favorite} disabled={disabled} onClick={() => act('edit', row, favoriteEdit(row))}>
    <Star size={17} aria-hidden fill={row.favorite ? 'currentColor' : 'none'} />
  </button>
}

function Row({ row, busy, locked, canView, stale, recent, act, connect, edit, resume, checking, group }: {
  row: Device; busy: boolean; locked: boolean; canView: boolean; stale: boolean; recent: boolean
  checking?: string; group: ReactNode
  act: Act; connect: () => void; edit: () => void; resume?: () => void
}) {
  const { control, clipboard, files, unattended: reconnect } = row.rights
  const enabled = available(row)
  const shared = !stale && row.sharing && canConnect(row)
  const [sound, setSound] = useState(false)
  const returning = host(row) ? trusted(row) : row.canReturn
  const bits = [row.role === 'saved' ? '未在本机绑定' : stale ? '状态待更新' : !enabled ? '已停用' : row.connected ? '已连接' : row.hostLocked ? '已锁屏，解锁后可连接' : shared ? '共享中' : online(row) ? '在线' : '离线']
  if (shared && needsPassword(row)) bits.push('需密码')
  if (shared && row.number) bits.push(displayCode(row.number))
  if (!stale && enabled && row.role !== 'share' && !control) bits.push('仅查看')
  if (!stale && enabled && returning && host(row) && !row.renewable) bits.push('固定期限')
  if (recent && row.lastConnected) bits.push(lastConnection(row.lastConnected))
  const grants = [clipboard && '同步新复制的文本', files && '自动接收文件'].filter(Boolean)
  return <article data-device-key={editorKey(row)} className={!stale && (row.connected || row.request) ? 'priority' : shared ? 'sharing' : ''}>
    <svg className="icon" aria-hidden><use href={host(row) ? '#devices-icon' : '#monitor'} /></svg>
    <h3 title={row.role === 'saved' ? originalName(row) : originalName(row) + ' · ' + (!host(row) && row.number || row.id.slice(0, 8))}>
      <bdi>{nameOf(row)}</bdi>
      {(bound(row) || row.bookKey) && !row.canImport && <Favorite row={row} disabled={busy || (!!row.bookKey && stale)} act={act} />}
      {group}
    </h3>
    <span className={'device-status' + (!stale && enabled && (online(row) || row.connected) ? ' online' : '')}
      title={!stale && trusted(row) ? '免验证码至 ' + expiry.format(row.trustedUntil! * 1000) : undefined}>{bits.join(' · ')}</span>
    <div className="tools">
      {resume ? <button onClick={resume}>返回会话</button> : !host(row) && row.role !== 'saved' && !row.connected &&
        <button disabled={busy || !!checking || stale || !enabled || !online(row) || row.hostLocked || !canView}
          aria-busy={checking === row.id} onClick={connect}>{checking === row.id ? '正在连接…' : '连接'}</button>}
      {row.connected || row.hostLocked || (returning && (host(row) || resume))
        ? <button className="light disconnect" title="结束当前连接并取消免验证" disabled={busy} onClick={() => act('disconnect', row)}>断开连接</button>
        : !stale && host(row) && enabled && row.needsCode && !row.request &&
          <button className="light" disabled={busy || locked} onClick={() => act('code', row)}>查看验证码</button>}
      {(bound(row) || !!row.bookKey) && <button className="text device-settings" disabled={busy || (!!row.bookKey && stale)} title="设备设置" aria-label={'设备设置：' + nameOf(row)} onClick={edit}>
        <Ellipsis aria-hidden size={21} />
      </button>}
      {!stale && pending(row) && <>
        <button className="light" disabled={busy} onClick={() => act('decline', row)}>拒绝</button>
        <button disabled={busy || locked} onClick={() => act('accept', row, { reconnect, clipboard, files, sound: sound && row.rights.sound })}>同意连接</button>
      </>}
    </div>
    {!stale && pending(row) && <>
      {row.alias && <p>对方设备：{originalName(row)}</p>}
      <p>{control ? '请求查看桌面并控制键鼠。' : '请求查看桌面。'}{reconnect && '连接后 24 小时内免验证码。'}
        {!!grants.length && grants.join('，') + '。'}</p>
      {row.rights.sound && <label className="policy-row share-sound">共享系统声音（不含麦克风）
        <input type="checkbox" role="switch" className="policy-switch" checked={sound} onChange={e => setSound(e.target.checked)} /></label>}
    </>}
  </article>
}

export function Devices({ ref, rows, stale: outOfDate, update, local, visible, locked, canView, open, home, waiting, refresh, sessions, resumeTab, checking, setChecking }: {
  ref: Ref<DeviceHandle>
  rows: Device[]; stale: boolean; update: (list: { rows: Device[]; stale: boolean }) => void
  local: { name: string; retrying: boolean; sharing: boolean }
  sessions: ReadonlyMap<string, number>; resumeTab: (tab: number) => void
  checking?: string; setChecking: (id?: string) => void
  visible: boolean; locked: boolean; canView: boolean; open: ControlHandle['open']
  home: () => void; waiting: (pending: boolean) => void; refresh: () => Promise<void>
}) {
  const [error, setError] = useState('')
  const [code, setCode] = useState<Code>()
  const [forget, setForget] = useState<Device>()
  const [editing, setEditing] = useState<string>()
  const [managing, setManaging] = useState<DeviceGroup>()
  const [busy, setBusy] = useState(false)
  const [search, setSearch] = useState('')
  const searchField = useRef<HTMLInputElement>(null)
  const [role, setRole] = useState('')
  const [onlineOnly, setOnline] = useState(false)
  const generation = useRef(0)
  const changing = useRef(false)
  const loading = useRef<{ connect?: string } | null>(null)
  const lastRaw = useRef('')
  const lastRead = useRef(0)
  const previousCount = useRef(sessions.size)
  const stale = outOfDate || local.retrying
  const current = editing && rows.find(row => editorKey(row) === editing)
  // A new filter starts at its first result. Presence updates must not move
  // the user back to the top while they're looking through a long directory.
  useLayoutEffect(() => {
    if (searchField.current?.offsetWidth) searchField.current.closest('main')?.scrollTo(0, 0)
  }, [search, role, onlineOnly])
  useEffect(() => { waiting(!stale && rows.some(pending)) }, [rows, stale, waiting])
  useEffect(() => {
    if (!visible) return
    const focusSearch = (event: KeyboardEvent) => {
      if (event.isComposing || event.defaultPrevented || event.altKey || document.querySelector('dialog[open]')) return
      const find = (event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'f'
      const slash = event.key === '/' && !event.metaKey && !event.ctrlKey && !(event.target instanceof HTMLInputElement)
      if ((!find && !slash) || !searchField.current?.offsetWidth) return
      event.preventDefault()
      searchField.current.focus()
      searchField.current.select()
    }
    document.addEventListener('keydown', focusSearch)
    return () => document.removeEventListener('keydown', focusSearch)
  }, [visible])
  useLayoutEffect(() => { setCode(undefined) }, [visible])
  useEffect(() => {
    if (editing && !current && !stale) setEditing(undefined)
  }, [editing, current, stale])
  useEffect(() => {
    if (code) {
      const target = rows.find(row => sameTarget(row, code.row))
      if (stale || !target || (code.value ? locked : !canView || !canConnect(target) ||
        needsPassword(target) !== needsPassword(code.row) || target.needsCode !== code.row.needsCode)) setCode(undefined)
    }
  }, [rows, locked, canView, code, stale])
  useEffect(() => {
    if (!visible) {
      setForget(undefined)
      setEditing(undefined)
      setManaging(undefined)
    }
  }, [visible])

  function act(op: Operation, row: Device, options = {}) {
    return perform({ op, row, options })
  }

  async function perform(task: { op: Operation; row: Device; options: object } | { op: 'group'; edit: GroupEdit }) {
    if (changing.current) return
    changing.current = true
    const stamp = ++generation.current
    if (loading.current?.connect) setChecking()
    loading.current = null
    setBusy(true)
    const { op } = task
    const automatic = op === 'automatic' || op === 'verified'
    try {
      const result = await command<{ code?: string }>('devices', op === 'group' ? task : op === 'edit'
        ? { op, id: task.row.id, edit: task.options } : { op, id: task.row.id, request: task.row.request, options: task.options })
      if (stamp !== generation.current) return
      if (op === 'group') {
        setManaging(undefined)
        setRole(task.edit.to ? 'group:' + task.edit.to : 'ungrouped')
        if (search.trim() === task.edit.from) setSearch('')
        return
      }
      if (op === 'edit') {
        setEditing(undefined)
        return
      }
      if (op === 'code' && result.code) setCode({ row: task.row, value: result.code })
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
      // A simultaneous edit may have merged fields not present in the form.
      if (stamp === generation.current && !automatic) await load()
    }
  }

  async function load(connect?: string) {
    if (changing.current || (connect && loading.current?.connect)) return
    const stamp = ++generation.current
    const request = loading.current = { connect }
    if (connect) setChecking(connect)
    try {
      const raw = await commandText('devices')
      if (stamp !== generation.current) return
      lastRead.current = Date.now()
      const list: Device[] = raw === lastRaw.current ? rows : JSON.parse(raw)
      if (raw !== lastRaw.current) {
        lastRaw.current = raw
        update({ rows: list, stale: false })
      }
      // The core validates the stored approval and the request again. A stale
      // row never authorizes a connection on its own.
      const auto = list.find(d => incoming(d) && (trusted(d) || verified(d)))
      if (!auto || locked) setError('')
      if (auto && !locked) {
        setCode(undefined)
        setForget(undefined)
        setEditing(undefined)
        setManaging(undefined)
        await act(verified(auto) ? 'verified' : 'automatic', auto)
      } else if (request.connect && canView) {
        const row = list.find(d => d.id === request.connect)
        const previous = rows.find(d => d.id === request.connect)
        if (!row || !canConnect(row) || !previous || !sameTarget(previous, row)) {
          message.info('这台电脑暂时无法连接。')
          return
        }
        if (row.role === 'share' && row.number && accountShare(row)) {
          open({ number:row.number, password:'', bindName:local.name }, nameOf(row))
        } else if (row.needsCode || needsPassword(row)) setCode({ row })
        else open({ device: row.id }, nameOf(row))
      }
    } catch {
      if (stamp === generation.current) {
        lastRaw.current = ''
        // Keep editor drafts through a transient failure. Stale shares are
        // hidden from both launchers and cannot be used to start a connection.
        if (!outOfDate) update({ rows, stale: true })
        setError('暂时无法获取设备状态，正在重试。')
        if (request.connect && !visible) message.info('暂时无法获取设备状态，正在重试。')
      }
    } finally {
      // A superseded poll cannot clear the guard of a newer connection request.
      if (loading.current === request) {
        loading.current = null
        if (request.connect) setChecking()
      }
    }
  }

  function reset() { setSearch(''); setRole(''); setOnline(false) }
  // A slow check can still refresh presence after the user chooses a new
  // target. It must not then open the old desktop or its password prompt.
  function cancelChoice() {
    if (!loading.current?.connect) return
    loading.current.connect = undefined
    setChecking()
  }
  useImperativeHandle(ref, () => ({ connect: load, cancelChoice, reset }))
  useLayoutEffect(cancelChoice, [search, role, onlineOnly, editing, managing])
  // Never let a late click continue into a different page or workspace state.
  useLayoutEffect(() => {
    if (loading.current && !changing.current) {
      generation.current++
      if (loading.current.connect) setChecking()
      loading.current = null
    }
  }, [visible, locked, canView, setChecking])
  const tick = useEffectEvent(() => { if (!loading.current) void load() })
  const afterClose = useEffectEvent(() => {
    // Closing a tab posts its stop asynchronously. Supersede an older
    // presence poll, but never interrupt a new connection choice.
    if (!loading.current?.connect) void load()
  })
  useEffect(() => {
    const closed = sessions.size < previousCount.current
    previousCount.current = sessions.size
    if (!closed) return
    const timer = setTimeout(afterClose, 600)
    return () => clearTimeout(timer)
  }, [sessions.size])
  const resume = useEffectEvent(() => {
    if (!document.hidden && (stale || Date.now() - lastRead.current > 2000)) tick()
  })
  useEffect(() => { if (visible) resume() }, [visible])
  useEffect(() => {
    tick()
    const interval = setInterval(tick, 6000)
    window.addEventListener('online', tick)
    document.addEventListener('visibilitychange', resume)
    return () => {
      clearInterval(interval)
      window.removeEventListener('online', tick)
      document.removeEventListener('visibilitychange', resume)
      generation.current++
      loading.current = null
    }
  }, [])

  // Presence and the home-page connection dialog stay live. Don't rebuild
  // an invisible directory on every status tick while sharing or viewing.
  const prompt = code && <CodeDialog code={code} bindName={local.name} close={() => setCode(undefined)} open={open} />
  if (!visible) return prompt ?? null

  const self = rows.find(row => row.role === 'self')
  const { groups, ungrouped, collection } = groupFilters(rows, role)
  const group = selectedGroup(rows, collection)
  const matches = deviceSearch(search)
  const filtering = !!search.trim() || onlineOnly || !!collection
  const showLocal = (!collection || (self && collection !== 'host' && collection !== 'viewer' && inCollection(self, collection))) &&
    (!onlineOnly || !local.retrying) && matches(local.name + ' 本机', self)
  const onlineNow = (row: Device) => !stale && online(row) && available(row)
  const shown = rows.filter(row => (!stale && incoming(row)) ||
    (row.role !== 'self' && !(stale && row.role === 'share') && (!onlineOnly || onlineNow(row)) && (collection !== 'host' || host(row)) && (collection !== 'viewer' || !host(row)) &&
      inCollection(row, collection) && matches(originalName(row), row, !host(row) ? row.number : undefined)))
    .sort(deviceOrder(onlineNow, collection === 'recent', nameOf))

  function groupTag(group?: string) {
    if (!group) return null
    const value = 'group:' + group
    const selected = collection === value
    return <button type="button" className="group" aria-pressed={selected}
      aria-label={(selected ? '取消分组筛选：' : '查看分组：') + group}
      onClick={() => {
        setRole(selected ? '' : value)
        setSearch('')
      }}>{group}</button>
  }

  return <section id="device" aria-labelledby="device-tab">
    <Message type="error">{error}</Message>
    <div className="tools" id="device-filters" hidden={!rows.length && !filtering}>
      <input ref={searchField} type="search" id="device-search" aria-label="搜索名称、备注、分组或设备代码" placeholder="搜索名称、备注、分组或代码" maxLength={64}
        autoComplete="off" value={search} onChange={e => setSearch(e.target.value)}
        onKeyDown={e => {
          if (e.nativeEvent.isComposing || e.repeat) return
          if (e.key === 'Escape') { setSearch(''); return }
          if (e.key !== 'Enter' || !search.trim() || stale || busy || checking || showLocal || shown.length !== 1) return
          const row = shown[0]!
          if (host(row)) return
          const tab = sessions.get(row.id)
          if (tab !== undefined) resumeTab(tab)
          else if (canView && canConnect(row)) void load(row.id)
        }} />
      <select id="device-role" aria-label="设备筛选" value={collection} onChange={e => setRole(e.target.value)}>
        <option value="">全部设备</option><option value="favorite">我的收藏</option><option value="recent">最近连接</option>
        <option value="viewer">我连接的电脑</option><option value="host">连接本机的设备</option>
        {!!groups.length && <optgroup label="分组">
          {ungrouped && <option value="ungrouped">未分组</option>}
          {groups.map(group => <option key={group} value={'group:' + group}>{group}</option>)}
        </optgroup>}
      </select>
      {group && <button type="button" className="text group-settings" disabled={busy || stale}
        aria-label={'管理分组：' + group.from} aria-haspopup="dialog" title="管理分组" onClick={() => setManaging(group)}>
        <Pencil size={16} aria-hidden />
      </button>}
      <label className="checkline"><input type="checkbox" id="device-online" checked={onlineOnly} onChange={e => setOnline(e.target.checked)} />仅在线</label>
      <button className="text" id="device-clear" hidden={!filtering} onClick={reset}>重置</button>
    </div>
    <div id="device-list">
      {showLocal && <article className="local-device">
        <svg className="icon" aria-hidden><use href="#monitor" /></svg>
        <h3 title={local.name}><bdi>{self?.alias || local.name}</bdi><span>本机</span>
          {self && <Favorite row={self} disabled={busy || stale} act={act} />}
          {groupTag(self?.group)}
        </h3>
        <span className={local.retrying ? 'device-status' : 'device-status online'}>
          {local.retrying ? '正在重连' : local.sharing ? '共享中' : '在线'}
          {collection === 'recent' && !!self?.lastConnected && ' · ' + lastConnection(self.lastConnected)}
        </span>
        {self && <div className="tools"><button className="text device-settings" disabled={busy || stale} title="设备设置"
          aria-label="设备设置：本机" onClick={() => setEditing(editorKey(self))}><Ellipsis aria-hidden size={21} /></button></div>}
      </article>}
      {shown.map(row => {
        const tab = row.role === 'viewer' ? sessions.get(row.id) : undefined
        return <Row key={row.id + (row.request || '')} row={row} act={act} locked={locked} canView={canView} checking={checking}
          resume={tab === undefined ? undefined : () => resumeTab(tab)}
          stale={stale} recent={collection === 'recent'} group={groupTag(row.group)} busy={busy} connect={() => load(row.id)} edit={() => setEditing(editorKey(row))} />
      })}
    </div>
    {!showLocal && !shown.length && <p id="device-empty" role="status">{error ? '正在重试…' : '没有匹配的设备'}</p>}
    {prompt}
    {managing && <GroupEditor initial={managing} live={group} groups={groups} busy={busy} stale={stale}
      close={() => setManaging(undefined)} save={edit => void perform({ op: 'group', edit })} />}
    {current && <DeviceEditor key={editing} stale={stale} name={current.role === 'self' ? local.name : originalName(current)}
      note={current} groups={groups} busy={busy} saved={current.role === 'saved'}
      save={edit => void act('edit', current, edit)} close={() => setEditing(undefined)}
      disconnect={current.role === 'viewer' && current.canReturn && !current.connected && !current.hostLocked && !sessions.has(current.id)
        ? () => { setEditing(undefined); void act('disconnect', current) } : undefined}
      forget={bound(current) ? () => { setEditing(undefined); setForget(current) } : undefined} />}
    {forget && <Confirmation title={`解除与「${nameOf(forget)}」的绑定？`} busy={busy} error="" confirm="解除绑定" danger
      close={() => setForget(undefined)} proceed={() => { void act('forget', forget); setForget(undefined) }}>
      <p>再次连接需要重新配对。</p>
    </Confirmation>}
  </section>
}
