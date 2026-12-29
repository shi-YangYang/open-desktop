import { useEffect, useImperativeHandle, useLayoutEffect, useRef, useState, type Ref } from 'react'
import { Confirmation, invalidMessage, message } from '@ui'
import type { Computer } from './Sharing'
import { Viewer, type ViewerRequest } from './viewer/Viewer'
import { deviceOrder } from '../../../Shared/Directory'
import { accountShare, nameOf, quickShare, sharing, type Device } from './Devices'

export type ControlHandle = { choose: (number: string) => void; open: (request: ViewerRequest, title?: string) => void; resume: (id: number) => void }
type Tab = { id: number; view: Viewer; title: string; alias: string; binding?: string }
type Props = {
  ref: Ref<ControlHandle>
  computer: Computer
  devices: Device[]
  enabled: boolean
  visible: boolean
  canOpen: boolean
  checking?: string
  home: () => void
  setSessions: (sessions: ReadonlyMap<string, number>) => void
  chooseShare: (id?: string) => void
  refresh: () => Promise<void>
}

// Keep the high-rate canvas and input loop outside the React commit cycle.
// Tabs own the lifetime of the viewer; background sessions pause their video.
export function Control({ ref, computer, devices, enabled, visible, canOpen, checking, home, setSessions, chooseShare, refresh }: Props) {
  const sequence = useRef(0)
  const tabList = useRef<HTMLDivElement>(null)
  const linkField = useRef<HTMLInputElement>(null)
  const passwordField = useRef<HTMLInputElement>(null)
  const [destination, setDestination] = useState('')
  const number = destination.replace(/\s/g, '').replace(/[０-９]/g, c => String(c.charCodeAt(0) - 0xff10))
    .replace(/^(\d{3})[-－](\d{3})[-－](\d{3})$/, '$1$2$3')
  const linkMode = /[^0-9－-]/.test(number)
  const [tabs, setTabs] = useState<Tab[]>([])
  const shares = devices.filter(d => sharing(d) && !tabs.some(tab => tab.binding === d.id)).sort(deviceOrder(sharing, false))
  const shortcut = shares.find(d => quickShare(d) && (shares.length === 1 || d.favorite || d.lastConnected))
  const known = number ? devices.find(d => d.role !== 'host' && d.number === number &&
    (d.role === 'share' || d.rights.enabled) && d.hostOnline && !d.connected) : undefined
  const direct = known && accountShare(known)
  const hostLocked = known?.hostLocked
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

  useEffect(() => {
    if (!enabled) {
      setDestination('')
      if (passwordField.current) passwordField.current.value = ''
    }
  }, [enabled])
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
    for (const { id, view } of tabs) {
      view.root.hidden = active !== id
      view.background(!visible || id !== active)
    }
    tabList.current?.querySelector('[aria-current]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [active, tabs, visible])

  function open(request: ViewerRequest, title?: string) {
    if (!enabled || !canOpen || !surfaces.current) return
    home()
    if (passwordField.current) passwordField.current.value = ''
    if (linkMode) setDestination('')
    const binding = 'device' in request ? request.device : undefined
    const peer = binding ? 'device:' + binding : 'number' in request ? 'number:' + request.number : undefined
    const existing = binding && tabs.find(tab => tab.binding === binding && !tab.view.closed)
    if (existing) { setActive(existing.id); return }
    if (peer) {
      for (const [id, entry] of viewers.current) {
        if (entry.peer === peer && !entry.view.closed) { setActive(id); return }
      }
    }
    if (viewers.current.size >= 6) { message.warning('最多同时连接 6 台设备。'); return }
    const id = ++sequence.current
    const template = document.querySelector<HTMLTemplateElement>('#viewer-template')!
    const root = template.content.firstElementChild!.cloneNode(true) as HTMLElement
    surfaces.current.append(root)
    try {
      const original = title || '设备 ' + id
      const view = new Viewer(root, request, (reason: string) => {
        viewers.current.delete(id)
        if (!alive.current) return
        setClipboard(current => current === view ? undefined : current)
        const fallback = [...viewers.current.keys()].at(-1)
        setTabs(last => last.filter(tab => tab.id !== id))
        setActive(last => last === id ? fallback : last)
        if (reason) message.info(original + ' · ' + reason)
        void refresh()
      }, setClipboard)
      if (!binding) view.onConnected = device => {
        // Pairing with a link or number only establishes an ID once connected.
        view.onConnected = undefined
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
      setTabs(last => [...last, { id, view, title: original, alias: '', binding }])
      setActive(id)
      void refresh()
    } catch {
      root.remove()
      message.error('无法启动远控画面，请检查系统运行组件。')
    }
  }
  useImperativeHandle(ref, () => ({
    open,
    resume(id) {
      const entry = viewers.current.get(id)
      if (!enabled || !entry || entry.view.closed) return
      home()
      setActive(id)
    },
    choose(number) {
      if (!canOpen) return
      setActive(undefined)
      setDestination(number)
      if (passwordField.current) passwordField.current.value = ''
      home()
      requestAnimationFrame(() => passwordField.current?.focus())
    },
  }))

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

  return <section id="control" hidden={!enabled} aria-label="控制其他设备">
    <div id="view-tabs" aria-label="设备标签" ref={tabList} hidden={!tabs.length}>
      {tabs.map(tab => {
        const device = devices.find(d => d.role === 'viewer' && d.id === tab.binding)
        const name = device ? nameOf(device) : tab.title
        const title = tab.alias ? tab.alias + ' · ' + name : name
        return <div className="tab" key={tab.id} aria-current={active === tab.id ? 'page' : undefined}>
          <button className="tab-label" title={title} onClick={() => setActive(tab.id)}>{tab.alias || name}</button>
          <button className="rename" title="标签备注 · 仅本次连接" aria-label={'备注 ' + title} aria-haspopup="dialog" onClick={() => rename(tab, name)}>✎</button>
          <button className="dismiss" aria-label={'结束本次远控 ' + title} onClick={() => tab.view.close()}>×</button>
        </div>
      })}
      <button id="new-view" disabled={tabs.length >= 6} onClick={() => {
        setActive(undefined)
        requestAnimationFrame(() => linkField.current?.focus())
      }}>＋ 新连接</button>
    </div>
    <form id="control-launch" hidden={active !== undefined} onSubmit={event => {
      event.preventDefault()
      if (checking || !canOpen || hostLocked || active !== undefined) return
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
        if (known?.needsPassword) open({ device: known.id, code: password }, nameOf(known))
        else open({ number, password, bindName }, number)
      } else {
        passwordField.current?.focus()
        message.warning('请输入 4～8 位数字连接密码。')
      }
    }}>
      <header className="launch-heading">
        <h2>控制其他设备</h2>
        {shares.length > 0 && canOpen && <div className="share-shortcuts">
          {shortcut && <button type="button" className="text" id="quick-share" disabled={!!checking} aria-busy={!!checking}
            title={nameOf(shortcut)} onClick={() => chooseShare(shortcut.id)}>
            <span>{checking ? '正在连接…' : '连接 ' + nameOf(shortcut)}</span>
          </button>}
          {(!shortcut || shares.length > 1) && <button type="button" className="text" id="choose-share" onClick={() => chooseShare()}>
            <span>{shortcut ? '全部 ' + shares.length + ' 台' : shares.length + ' 台电脑正在共享'}</span>
            <svg className="icon" aria-hidden><use href="#arrow" /></svg>
          </button>}
        </div>}
      </header>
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
          {!linkMode && !direct && <div className="field">
            <svg className="icon" aria-hidden><use href="#lock" /></svg>
            <input ref={passwordField} id="control-password" type="password" aria-label="连接密码" inputMode="numeric"
              disabled={hostLocked} placeholder={hostLocked ? '电脑已锁屏' : returning ? '免验证，可留空' : '连接密码'} autoComplete="off" />
          </div>}
        </div>
        <button id="connect-peer" disabled={!!checking || !canOpen || hostLocked}>{hostLocked ? '等待解锁' : '连接'}<svg className="icon" aria-hidden><use href="#arrow" /></svg></button>
      </div>
    </form>
    <div id="viewers" ref={surfaces} />
    {clipboard && <Confirmation title="开启剪贴板同步？" confirm="开启同步" busy={false} error=""
      close={() => setClipboard(undefined)} proceed={() => {
        setClipboard(undefined)
        if (visible && active !== undefined && viewers.current.get(active)?.view === clipboard &&
            clipboard.online && !clipboard.clip.hidden && !clipboard.syncing) clipboard.send('clip', 'on')
      }}>
      <p>本次连接中，双方新复制的文本会互相同步，可能包含敏感信息。</p>
    </Confirmation>}
  </section>
}
