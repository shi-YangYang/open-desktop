import { useEffect, useImperativeHandle, useLayoutEffect, useRef, useState, type Ref } from 'react'
import { Confirmation, invalidMessage, message } from '@ui'
import type { Computer } from './Sharing'
import { Viewer } from './viewer/Viewer'

type Request = { link: string; bindName: string } | { device: string; code?: string }
export type ControlHandle = { open: (request: Request, title?: string) => void }
type Tab = { id: number; view: Viewer; title: string; alias: string }
type Props = {
  ref: Ref<ControlHandle>
  computer: Computer
  enabled: boolean
  visible: boolean
  canOpen: boolean
  home: () => void
  refresh: () => Promise<void>
}

// Keep the high-rate canvas and input loop outside the React commit cycle.
// Tabs own the lifetime of the viewer; background sessions pause their video.
export function Control({ ref, computer, enabled, visible, canOpen, home, refresh }: Props) {
  const sequence = useRef(0)
  const tabList = useRef<HTMLDivElement>(null)
  const linkField = useRef<HTMLInputElement>(null)
  const surfaces = useRef<HTMLDivElement>(null)
  const [tabs, setTabs] = useState<Tab[]>([])
  const [active, setActive] = useState<number>()
  const [clipboard, setClipboard] = useState<Viewer>()
  const [relayOnly, setRelayOnly] = useState(false)
  const viewers = useRef(new Map<number, Viewer>())
  const alive = useRef(true)

  useEffect(() => {
    const close = () => { for (const v of viewers.current.values()) v.close() }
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

  function open(request: Request, title?: string) {
    if (!enabled || !canOpen || !surfaces.current) return
    home()
    const key = document.querySelector<HTMLInputElement>('#secret')
    if (key) key.value = ''
    if (viewers.current.size >= 6) { message.warning('最多同时连接 6 台设备。'); return }
    const id = ++sequence.current
    const template = document.querySelector<HTMLTemplateElement>('#viewer-template')!
    const root = template.content.firstElementChild!.cloneNode(true) as HTMLElement
    surfaces.current.append(root)
    try {
      const original = title || '设备 ' + id
      const view = new Viewer(root, { ...request, relayOnly }, (reason: string) => {
        viewers.current.delete(id)
        if (!alive.current) return
        setClipboard(current => current === view ? undefined : current)
        const fallback = [...viewers.current.keys()].at(-1)
        setTabs(last => last.filter(tab => tab.id !== id))
        setActive(last => last === id ? fallback : last)
        if (reason) message.info(original + ' · ' + reason)
        void refresh()
      }, setClipboard)
      const editor: HTMLDialogElement = view.editor
      const field = editor.querySelector('input')!
      editor.querySelector('bdi')!.textContent = original
      editor.querySelector<HTMLButtonElement>('button[type=button]')!.onclick = () => editor.close()
      editor.querySelector('form')!.onsubmit = event => {
        event.preventDefault()
        if (view.closed || view.backgrounded || !editor.open) return
        const alias = field.value.trim()
        setTabs(last => last.map(tab => tab.id === id ? { ...tab, alias } : tab))
        editor.close()
      }
      viewers.current.set(id, view)
      setTabs(last => [...last, { id, view, title: original, alias: '' }])
      setActive(id)
      void refresh()
    } catch {
      root.remove()
      message.error('无法启动远控画面，请检查系统运行组件。')
    }
  }
  useImperativeHandle(ref, () => ({ open }))

  function rename({ view, alias, id }: Tab) {
    if (active !== id || view.closed || view.backgrounded) return
    view.releaseKeys?.()
    const editor: HTMLDialogElement = view.editor
    const input = editor.querySelector('input')!
    input.value = alias
    editor.showModal()
    input.select()
  }

  return <section id="control" hidden={!enabled} aria-label="控制其他设备">
    <div id="view-tabs" aria-label="设备标签" ref={tabList} hidden={!tabs.length}>
      {tabs.map(tab => {
        const title = tab.alias ? tab.alias + ' · ' + tab.title : tab.title
        return <div className="tab" key={tab.id} aria-current={active === tab.id ? 'page' : undefined}>
          <button className="tab-label" title={title} onClick={() => setActive(tab.id)}>{tab.alias || tab.title}</button>
          <button className="rename" title="标签备注 · 仅本次连接" aria-label={'备注 ' + title} aria-haspopup="dialog" onClick={() => rename(tab)}>✎</button>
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
      const link = linkField.current!.value.trim()
      if (active !== undefined) return
      if (!link) { message.warning('请粘贴配对链接。'); return }
      linkField.current!.value = ''
      open({ link, bindName: computer.name.trim() || computer.placeholder })
    }}>
      <header className="launch-heading">
        <h2>控制其他设备</h2>
        <label className="policy-row">仅使用中转<input id="relay-only" type="checkbox" role="switch" className="policy-switch"
          checked={relayOnly} onChange={event => setRelayOnly(event.target.checked)} /></label>
      </header>
      <label className="new-view-name">本机名称
        <input id="viewer-name" maxLength={32} autoComplete="off" placeholder={computer.placeholder} value={computer.name}
          onChange={e => computer.setName(e.target.value)} />
      </label>
      <div className="launch-entry">
        <div className="field">
          <svg className="icon" aria-hidden><use href="#link" /></svg>
          <input ref={linkField} type="password" id="control-link" aria-label="配对链接" placeholder="粘贴配对链接" maxLength={2048}
            autoComplete="off" onInvalid={invalidMessage('请粘贴配对链接。')} required />
        </div>
        <button id="connect-peer" disabled={!canOpen}>连接<svg className="icon" aria-hidden><use href="#arrow" /></svg></button>
      </div>
    </form>
    <div id="viewers" ref={surfaces} />
    {clipboard && <Confirmation title="开启剪贴板同步？" confirm="开启同步" busy={false} error=""
      close={() => setClipboard(undefined)} proceed={() => {
        setClipboard(undefined)
        if (visible && active !== undefined && viewers.current.get(active) === clipboard &&
            clipboard.online && !clipboard.clip.hidden && !clipboard.syncing) clipboard.send('clip', 'on')
      }}>
      <p>本次连接中，双方新复制的文本会互相同步，可能包含敏感信息。</p>
    </Confirmation>}
  </section>
}
