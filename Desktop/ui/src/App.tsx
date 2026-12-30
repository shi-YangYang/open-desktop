import { useEffect, useLayoutEffect, useRef, useState, type ComponentProps } from 'react'
import { createRoot } from 'react-dom/client'
import { Message, Messages, Spinner } from '@ui'
import { Login, Settings, type Account } from './Account'
import { Control, type ControlHandle } from './Control'
import { Devices, type Device, type DeviceHandle } from './Devices'
import { Displays, Sharing } from './Sharing'
import { launch } from './native'
import { useSession } from './useSession'

type Boot = Awaited<ReturnType<typeof launch>>
type Session = ReturnType<typeof useSession>
const pages = { home: ['首页', 'home-icon'], device: ['我的设备', 'devices-icon'], settings: ['设置', 'gear'] } as const
type Page = keyof typeof pages
const pageIDs = Object.keys(pages) as Page[]
const computerName = { darwin: 'Mac', windows: 'Windows 电脑', linux: 'Ubuntu 电脑' }
const localNameKey = 'open-desktop.local-name'

function readName() {
  try { return localStorage.getItem(localNameKey)?.slice(0, 32) ?? '' }
  catch { return '' }
}

function listEdge(main: HTMLElement) {
  return Math.max(main.getBoundingClientRect().top, main.querySelector('#device-filters')?.getBoundingClientRect().bottom ?? 0)
}

// Pin the first readable device when leaving or replacing the list, without
// measuring rows on scroll. A delayed poll can reorder favorites on return.
function rememberList(main: HTMLElement) {
  if (main.scrollTop <= 0) return
  const edge = listEdge(main)
  const row = [...main.querySelectorAll<HTMLElement>('[data-device-key]')].find(item => item.getBoundingClientRect().top >= edge)
  return { offset: main.scrollTop, key: row?.dataset.deviceKey, gap: row ? row.getBoundingClientRect().top - edge : 0 }
}

function Workspace({ boot, account, action, busy, offline, snapshot, refresh }: Session & { boot: Boot; account: Account }) {
  const [page, setPage] = useState<Page>('home')
  const [name, setName] = useState(readName)
  const [display, setDisplay] = useState<ComponentProps<typeof Sharing>['display']>()
  const [update, setUpdate] = useState(false)
  const [{ rows, stale }, setDevices] = useState<{ rows: Device[]; stale: boolean }>({ rows: [], stale: false })
  const [sessions, setSessions] = useState<ReadonlyMap<string, number>>(new Map())
  const [checking, setChecking] = useState<string>()
  const [waiting, setWaiting] = useState(false)
  const [requestedDownload, setDownloading] = useState(false)
  const [starting, setStarting] = useState(false)
  const control = useRef<ControlHandle>(null)
  const directory = useRef<DeviceHandle>(null)
  const main = useRef<HTMLElement>(null)
  const devicePosition = useRef<ReturnType<typeof rememberList>>(undefined)
  const { active = false, viewers = 0, installed = '', download = null } = snapshot ?? {}
  const downloading = requestedDownload || !!download
  const enabled = !active && !installed
  const canOpen = enabled && !offline && !starting && !downloading
  const locked = !!(active || viewers || installed || downloading || starting)
  const computer = { name, setName, placeholder: computerName[boot.platform] }
  const localName = name.trim() || computer.placeholder
  const home = () => select('home')

  function select(next: Page) {
    if (page !== next) directory.current?.cancelChoice()
    if (page === 'device' && next !== page && main.current) devicePosition.current = rememberList(main.current)
    setPage(next)
  }

  function replaceDevices(next: { rows: Device[]; stale: boolean }) {
    if (page === 'device' && main.current && next.rows !== rows) devicePosition.current = rememberList(main.current)
    setDevices(next)
  }

  // The three pages share a scroller. Restore only the directory, not the
  // previous screen's offset, when returning from a remote session.
  useLayoutEffect(() => {
    if (page !== 'device' && main.current) main.current.scrollTop = 0
  }, [page])
  useLayoutEffect(() => {
    const pane = main.current
    if (page !== 'device' || !pane) return
    const position = devicePosition.current
    pane.scrollTop = position?.offset ?? 0
    if (!position?.key) return
    const row = [...pane.querySelectorAll<HTMLElement>('[data-device-key]')].find(item => item.dataset.deviceKey === position.key)
    if (row) pane.scrollTop += row.getBoundingClientRect().top - listEdge(pane) - position.gap
  }, [page, rows])
  useEffect(() => {
    // Store just this computer's display name, never the connection form.
    try {
      if (name.trim()) localStorage.setItem(localNameKey, name.trim())
      else localStorage.removeItem(localNameKey)
    } catch { /* Storage may be disabled in a managed WebView. */ }
  }, [name])
  useEffect(() => {
    if (installed || (active && page === 'settings')) select('home')
    else if (downloading && !active && page !== 'settings') select('settings')
    if (installed) setDownloading(false)
  }, [active, page, installed, downloading])
  useEffect(() => {
    if (boot.platform === 'windows') window.encoderAvailable(true, boot.stream)
    return () => window.encoderAvailable(false)
  }, [boot])
  const disabled = { home: downloading, device: downloading || !!installed, settings: active || !!installed }
  return <div id="desktop" data-retrying={account.retrying || offline ? '' : undefined}>
    <aside className="rail">
      <div className="rail-account">
        <span className="avatar"><svg className="icon" aria-hidden><use href="#monitor" /></svg></span>
        <strong id="computer-name">{localName}</strong>
        <span id="identity">{account.retrying || offline ? '正在重试' : account.authenticated ? '钉钉已登录' : '已连接服务'}</span>
      </div>
      <nav aria-label="远程桌面">
        {pageIDs.map(id => <button className="nav-item" id={id + '-tab'} title={pages[id][0]} key={id}
          aria-current={page === id ? 'page' : undefined} disabled={disabled[id]}
          aria-label={id === 'settings' && update ? '设置，有新版本' : undefined}
          data-live={id === 'home' && active ? '' : undefined}
          data-waiting={id === 'device' && waiting ? '' : undefined}
          data-update={id === 'settings' && update ? '' : undefined} onClick={() => {
            if (id === 'device' && page === id) main.current?.scrollTo(0, 0)
            else select(id)
          }}>
          <svg className="icon" aria-hidden><use href={'#' + pages[id][1]} /></svg><span>{pages[id][0]}</span>
        </button>)}
      </nav>
      <div className="brand" aria-label="Open Desktop"><span>Open Desktop</span></div>
    </aside>
    <main ref={main}>
      <Devices ref={directory} rows={rows} stale={stale} update={replaceDevices} visible={page === 'device'} locked={locked && !snapshot?.link} canView={canOpen && viewers < 6} waiting={setWaiting}
        checking={checking} setChecking={setChecking} sessions={sessions} resumeTab={tab => control.current?.resume(tab)}
        local={{ name: localName, retrying: account.retrying || offline, sharing: active }}
        home={home} refresh={refresh} open={(request, title) => control.current?.open(request, title)} />
      <div id="home" hidden={page !== 'home'}>
        <Sharing data={snapshot} signedIn={!!account.authenticated} server={account.server} offline={offline} computer={computer} display={display}
          refresh={refresh} pinned={boot.pinned} starting={starting} setStarting={setStarting} />
        <Control ref={control} devices={rows} stale={stale || !!account.retrying || offline} computer={computer} enabled={enabled} visible={enabled && page === 'home'}
          checking={checking} cancelChoice={() => directory.current?.cancelChoice()} canOpen={canOpen} home={home} setSessions={setSessions} chooseShare={id => {
            if (id) directory.current?.connect(id)
            else { devicePosition.current = undefined; directory.current?.reset(); select('device') }
          }} refresh={refresh} />
      </div>
      <section id="settings" aria-labelledby="settings-tab" hidden={page !== 'settings'}>
        {boot.platform === 'windows' && <Displays visible={page === 'settings'} value={display?.id ?? ''} select={setDisplay} />}
        <div id="account-settings">
          <Settings visible={page === 'settings'} account={account} action={action} busy={busy} active={active} installed={installed} viewers={viewers}
            download={download} downloading={downloading} setDownloading={setDownloading} showBadge={setUpdate} refresh={refresh} />
        </div>
      </section>
    </main>
  </div>
}

function App({ boot }: { boot: Boot }) {
  const session = useSession()
  const { account, offline, busy, action } = session
  return <>
    <Messages key={account?.phase === 'ready' ? 'workspace' : 'login'} />
    <Message type="warning">{offline ? '本机服务暂时无响应，正在重试。' : ''}</Message>
    {boot.platform === 'darwin' && <div data-tauri-drag-region="" aria-hidden="true" />}
    {!account
      ? <div id="startup" role="status" aria-label={offline ? '正在重试' : '正在连接'}><Spinner /></div>
      : account.phase === 'ready'
      ? <Workspace key={account.server} boot={boot} {...session} account={account} />
      : <div id="gate" className="access-page">
          <div className="access-scene"><div className="brand">Open Desktop</div></div>
          <div id="account"><Login account={account} busy={busy} action={action} /></div>
        </div>}
  </>
}

const root = createRoot(document.getElementById('root')!)
launch().then(boot => {
  document.documentElement.dataset.platform = boot.platform
  root.render(<App boot={boot} />)
}).catch(() => {
  root.render(<p id="startup" role="alert">无法载入桌面服务，请关闭程序并重新打开。</p>)
})
