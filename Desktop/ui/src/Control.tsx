import { useEffect, useImperativeHandle, useLayoutEffect, useRef, useState, type Ref } from 'react'
import { ArrowUpRight, LockKeyhole, Monitor, Star } from 'lucide-react'
import { Confirmation, invalidMessage, message } from '@ui'
import type { Computer } from './Sharing'
import { Viewer, type ViewerRequest } from './viewer/Viewer'
import { deviceCode, deviceForCode, quickComputers, sessionLabels } from '../../../Shared/Directory'
import { accountShare, canConnect, nameOf, needsPassword, type Device } from './Devices'

export type ControlHandle = { open: (request: ViewerRequest, title?: string) => void; resume: (id: number) => void }
type Tab = { id: number; view: Viewer; title: string; alias: string; binding?: string; group?: string; suffix?: string }
const reachable = (d: Device) => d.hostOnline && (d.role === 'share' || d.role === 'viewer' && d.rights.enabled)
type Props = {
  ref: Ref<ControlHandle>
  computer: Computer
  devices: Device[]
  stale: boolean
  enabled: boolean
  visible: boolean
  canOpen: boolean
  checking?: string
  cancelChoice: () => void
  home: () => void
  setSessions: (sessions: ReadonlyMap<string, number>) => void
  chooseShare: (id?: string) => void
  refresh: () => Promise<void>
}

// Keep the high-rate canvas and input loop outside the React commit cycle.
// Tabs own the lifetime of the viewer; background sessions pause their video.
export function Control({ ref, computer, devices, stale, enabled, visible, canOpen, checking, cancelChoice, home, setSessions, chooseShare, refresh }: Props) {
  const sequence = useRef(0)
  const tabList = useRef<HTMLDivElement>(null)
  const linkField = useRef<HTMLInputElement>(null)
  const passwordField = useRef<HTMLInputElement>(null)
  const retry = useRef<{ id: number; number: string } | undefined>(undefined)
  const [destination, setDestination] = useState('')
  const number = deviceCode(destination)
  const linkMode = /[^0-9－–—-]/.test(number)
  const [tabs, setTabs] = useState<Tab[]>([])
  const recentTabs = useRef<number[]>([])
  // A missed poll must not rename open tabs or make an old code actionable.
  const live = stale ? [] : devices
  const quick = quickComputers(live, d => canConnect(d) && !tabs.some(tab => tab.binding === d.id), nameOf)
  const target = deviceForCode(live, number, reachable)
  const opened = target?.role === 'viewer' && !target.hostLocked
    ? tabs.find(tab => tab.binding === target.id && !tab.view.closed) : undefined
  const known = target?.connected ? undefined : target
  const direct = known && accountShare(known)
  const hostLocked = target?.hostLocked
  const returning = known?.canReturn && !known.needsCode && !known.needsPassword && !hostLocked ? known : undefined
  const surfaces = useRef<HTMLDivElement>(null)
  const [active, setActive] = useState<number>()
  const [clipboard, setClipboard] = useState<Viewer>()
  const viewers = useRef(new Map<number, { view: Viewer; peer?: string }>())
  const alive = useRef(true)

  useLayoutEffect(() => {
    const sessions = new Map<string, number>()
    for (const tab of tabs) if (tab.binding) sessions.set(tab.binding, tab.id)
    setSessions(sessions)
  }, [tabs, setSessions])

  useLayoutEffect(() => {
    if (!visible) retry.current = undefined
    if (!enabled) setDestination('')
    if ((!enabled || hostLocked) && passwordField.current) passwordField.current.value = ''
  }, [enabled, visible, hostLocked])
  useEffect(() => {
    const close = () => { for (const { view } of viewers.current.values()) view.close() }
    window.addEventListener('pagehide', close)
    return () => {
      alive.current = false
      window.removeEventListener('pagehide', close)
      close()
    }
  }, [])
  useLayoutEffect(() => {
    if (active !== undefined) recentTabs.current = [...recentTabs.current.filter(id => id !== active), active]
    for (const { id, view } of tabs) {
      view.root.hidden = active !== id
      view.background(!visible || id !== active)
    }
    tabList.current?.querySelector('[aria-current]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [active, tabs, visible])

  function clearEntry() {
    retry.current = undefined
    setDestination('')
    if (passwordField.current) passwordField.current.value = ''
  }
  function resume(id: number) {
    const entry = viewers.current.get(id)
    if (!enabled || !entry || entry.view.closed) return
    cancelChoice()
    clearEntry()
    home()
    setActive(id)
  }
  function open(request: ViewerRequest, title?: string, enteredNumber?: string) {
    if (!enabled || !canOpen || !surfaces.current) return
    const binding = 'device' in request ? request.device : undefined
    const peer = binding ? 'device:' + binding : 'number' in request ? 'number:' + request.number : undefined
    const existing = binding && tabs.find(tab => tab.binding === binding && !tab.view.closed)
    if (existing) return resume(existing.id)
    if (peer) {
      for (const [id, entry] of viewers.current) {
        if (entry.peer === peer && !entry.view.closed) return resume(id)
      }
    }
    if (viewers.current.size >= 6) { message.warning('最多同时连接 6 台设备。'); return }
    home()
    clearEntry()
    const id = ++sequence.current
    const template = document.querySelector<HTMLTemplateElement>('#viewer-template')!
    const root = template.content.firstElementChild!.cloneNode(true) as HTMLElement
    surfaces.current.append(root)
    try {
      const original = title || '设备 ' + id
      let connected = false
      const view = new Viewer(root, request, (reason: string) => {
        viewers.current.delete(id)
        if (!alive.current) return
        setClipboard(current => current === view ? undefined : current)
        recentTabs.current = recentTabs.current.filter(other => viewers.current.has(other))
        // A failed first connection must not reactivate a different
        // computer's keyboard, whether opened by code, link or device card.
        const fallback = reason && !connected ? undefined : recentTabs.current.at(-1) ?? [...viewers.current.keys()].at(-1)
        if (retry.current?.id === id) {
          if (reason) setDestination(retry.current.number)
          retry.current = undefined
        }
        setTabs(last => last.filter(tab => tab.id !== id))
        setActive(last => last === id ? fallback : last)
        if (reason) message.info(original + ' · ' + reason)
        void refresh()
      }, setClipboard)
      // Only the number typed into this form can survive a failed first attempt.
      if (enteredNumber) retry.current = { id, number: enteredNumber }
      view.onConnected = device => {
        connected = true
        if (retry.current?.id === id) retry.current = undefined
        if (!device) return
        // Pairing with a link or number only establishes an ID once connected.
        view.onConnected = undefined
        if (binding) return
        const entry = viewers.current.get(id)
        if (entry) entry.peer = 'device:' + device
        if (!view.closed) setTabs(last => last.map(tab => tab.id === id ? { ...tab, binding: device } : tab))
      }
      const editor: HTMLDialogElement = view.editor
      const field = editor.querySelector('input')!
      editor.querySelector<HTMLButtonElement>('button[type=button]')!.onclick = () => editor.close()
      editor.querySelector('form')!.onsubmit = event => {
        event.preventDefault()
        if (view.closed || view.backgrounded || !editor.open) return
        const alias = field.value.trim()
        setTabs(last => last.map(tab => tab.id === id ? { ...tab, alias } : tab))
        editor.close()
      }
      viewers.current.set(id, { view, peer })
      const source = 'number' in request ? deviceForCode(live, request.number, reachable)
        : live.find(d => d.role === 'viewer' && d.id === binding)
      const suffix = ('number' in request ? request.number : source?.number)?.slice(-4)
      setTabs(last => [...last, { id, view, title: original, alias: '', binding, group: source?.group, suffix }])
      setActive(id)
      void refresh()
    } catch {
      root.remove()
      message.error('无法启动远控画面，请检查系统运行组件。')
    }
  }
  useImperativeHandle(ref, () => ({ open, resume }))

  function rename({ view, alias, id }: Tab, name: string) {
    if (active !== id || view.closed || view.backgrounded) return
    view.releaseKeys?.()
    const editor: HTMLDialogElement = view.editor
    editor.querySelector('bdi')!.textContent = name
    const input = editor.querySelector('input')!
    input.value = alias
    editor.showModal()
    input.select()
  }

  const names = tabs.map(tab => {
    const device = devices.find(d => d.role === 'viewer' && d.id === tab.binding)
    return {
      title: device ? nameOf(device) : tab.title,
      group: device ? device.group : tab.group,
      suffix: device ? device.number?.slice(-4) : tab.suffix,
    }
  })
  const labels = sessionLabels(names.map((name, i) => ({ ...name, title: tabs[i]!.alias || name.title })))
  return <section id="control" hidden={!enabled} aria-label="控制其他设备">
    <div id="view-tabs" aria-label="设备标签" ref={tabList} hidden={!tabs.length}>
      {tabs.map((tab, index) => {
        const name = names[index]!.title
        const title = tab.alias ? labels[index] + ' · ' + name : labels[index]
        return <div className="tab" key={tab.id} aria-current={active === tab.id ? 'page' : undefined}>
          <button className="tab-label" title={title} onClick={() => resume(tab.id)}>{labels[index]}</button>
          <button className="rename" title="标签备注 · 仅本次连接" aria-label={'备注 ' + title} aria-haspopup="dialog" onClick={() => rename(tab, name)}>✎</button>
          <button className="dismiss" aria-label={'结束本次远控 ' + title} onClick={() => tab.view.close()}>×</button>
        </div>
      })}
      <button id="new-view" disabled={tabs.length >= 6} onClick={() => {
        cancelChoice()
        retry.current = undefined
        setActive(undefined)
        requestAnimationFrame(() => linkField.current?.focus())
      }}>＋ 新连接</button>
    </div>
    <form id="control-launch" hidden={active !== undefined} onInput={checking ? cancelChoice : undefined} onSubmit={event => {
      event.preventDefault()
      if (checking || !canOpen || hostLocked || active !== undefined) return
      if (opened) return resume(opened.id)
      const bindName = computer.name.trim() || computer.placeholder
      if (linkMode) {
        if (!destination.trim().startsWith('spark-sharkode://')) {
          message.warning('请输入 9 位设备代码或粘贴完整配对链接。')
          return
        }
        open({ link: destination.trim(), bindName })
        return
      }
      if (!/^[1-9][0-9]{8}$/.test(number)) {
        linkField.current?.focus()
        message.warning('请输入 9 位设备代码。')
        return
      }
      const password = passwordField.current?.value ?? ''
      if (direct) {
        if (known.role === 'share') open({ number, password: '', bindName }, nameOf(known))
        else open({ device: known.id }, nameOf(known))
      } else if (!password && returning) open({ device: returning.id }, nameOf(returning))
      else if (/^[0-9]{4,8}$/.test(password)) {
        if (known?.needsPassword) open({ device: known.id, code: password }, nameOf(known), number)
        else open({ number, password, bindName }, number, number)
      } else {
        passwordField.current?.focus()
        message.warning('请输入 4～8 位数字连接密码。')
      }
    }}>
      <header className="launch-heading">
        <h2>控制其他设备</h2>
        {quick.total > 0 && <button type="button" className="text" id="choose-share" onClick={() => chooseShare()}>
          {quick.total > quick.items.length && `${quick.total} 台可连接 · `}全部设备
          <svg className="icon" aria-hidden><use href="#arrow" /></svg>
        </button>}
      </header>
      {quick.total > 0 && <div className="quick-computers" role="group" aria-label="可连接的电脑">
        {quick.items.map(({ row, name, detail, ambiguous }) => {
          const password = needsPassword(row)
          const hint = password ? '需密码' : row.needsCode ? '需验证码' : row.sharing ? '共享中' : '在线'
          return <button key={row.id} type="button" disabled={!!checking || !canOpen} aria-busy={checking === row.id}
            title={[name, detail, hint].filter(Boolean).join(' · ')} onClick={() => chooseShare(row.id)}>
            <span className="quick-icon"><Monitor size={20} aria-hidden /></span>
            <span className="quick-info">
              <strong><bdi>{name}</bdi>{row.favorite && <Star size={13} fill="currentColor" aria-label="已收藏" />}</strong>
              <span>{checking === row.id ? '正在连接…' : ambiguous && detail ? detail : [hint, detail].filter(Boolean).join(' · ')}</span>
            </span>
            {password || row.needsCode ? <LockKeyhole size={16} aria-hidden /> : <ArrowUpRight size={17} aria-hidden />}
          </button>
        })}
      </div>}
      <label className="new-view-name">本机名称
        <input id="viewer-name" maxLength={32} autoComplete="off" placeholder={computer.placeholder} value={computer.name}
          onChange={e => computer.setName(e.target.value)} />
      </label>
      <div className="launch-entry">
        <div className="dest-fields">
          <div className="field">
            <svg className="icon" aria-hidden><use href={linkMode ? '#link' : '#monitor'} /></svg>
            <input ref={linkField} type={linkMode ? 'password' : 'text'} id="control-link" aria-label="设备代码或配对链接"
              placeholder="设备代码或配对链接" maxLength={2048} autoComplete="off" spellCheck={false} value={destination}
              onChange={event => {
                setDestination(event.target.value)
                if (passwordField.current) passwordField.current.value = ''
              }} onInvalid={invalidMessage('请输入设备代码或粘贴配对链接。')} required />
          </div>
          {!linkMode && !direct && !opened && <div className="field">
            <svg className="icon" aria-hidden><use href="#lock" /></svg>
            <input ref={passwordField} id="control-password" type="password" aria-label="连接密码" inputMode="numeric"
              disabled={hostLocked} placeholder={hostLocked ? '电脑已锁屏' : returning ? '免验证，可留空' : '连接密码'} autoComplete="off" />
          </div>}
        </div>
        <button id="connect-peer" disabled={!!checking || !canOpen || hostLocked}>{opened ? '返回会话' : hostLocked ? '等待解锁' : '连接'}<svg className="icon" aria-hidden><use href="#arrow" /></svg></button>
      </div>
    </form>
    <div id="viewers" ref={surfaces} />
    {clipboard && <Confirmation title="开启剪贴板同步？" confirm="开启同步" busy={false} error=""
      close={() => setClipboard(undefined)} proceed={() => {
        setClipboard(undefined)
        if (visible && active !== undefined && viewers.current.get(active)?.view === clipboard) clipboard.startClipboard()
      }}>
      <p>本次连接中，双方新复制的文本会互相同步，可能包含敏感信息。</p>
    </Confirmation>}
  </section>
}
