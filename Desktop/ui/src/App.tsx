import { useEffect, useRef, useState, type ComponentProps } from 'react'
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

function Workspace({ boot, account, action, busy, offline, snapshot, refresh }: Session & { boot: Boot; account: Account }) {
  const [page, select] = useState<Page>('home')
  const [name, setName] = useState(readName)
  const [display, setDisplay] = useState<ComponentProps<typeof Sharing>['display']>()
  const [update, setUpdate] = useState(false)
  const [{ rows, stale }, setDevices] = useState<{ rows: Device[]; stale: boolean }>({ rows: [], stale: false })
  const [sessions, setSessions] = useState<ReadonlyMap<string, number>>(new Map())
  const [checking, setChecking] = useState<string>()
  const [waiting, setWaiting] = useState(false)
  const [downloading, setDownloading] = useState(false)
  const [starting, setStarting] = useState(false)
  const control = useRef<ControlHandle>(null)
  const directory = useRef<DeviceHandle>(null)
  const { active = false, viewers = 0, installed = '', download = null } = snapshot ?? {}
  const enabled = !active && !installed
  const canOpen = enabled && !offline && !starting && !downloading
  const locked = !!(active || viewers || installed || downloading || starting)
  const computer = { name, setName, placeholder: computerName[boot.platform] }
  const localName = name.trim() || computer.placeholder
  const home = () => select('home')

  useEffect(() => {
    // Store just this computer's display name, never the connection form.
    try {
      if (name.trim()) localStorage.setItem(localNameKey, name.trim())
      else localStorage.removeItem(localNameKey)
    } catch { /* Storage may be disabled in a managed WebView. */ }
  }, [name])
  useEffect(() => {
    if (installed || (active && page === 'settings')) select('home')
    if (installed) setDownloading(false)
  }, [active, page, installed])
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
          data-update={id === 'settings' && update ? '' : undefined} onClick={() => select(id)}>
          <svg className="icon" aria-hidden><use href={'#' + pages[id][1]} /></svg><span>{pages[id][0]}</span>
        </button>)}
      </nav>
      <div className="brand" aria-label="Open Desktop"><span>Open Desktop</span></div>
    </aside>
    <main>
      <Devices ref={directory} rows={rows} stale={stale} update={setDevices} visible={page === 'device'} locked={locked && !snapshot?.link} canView={canOpen && viewers < 6} waiting={setWaiting}
        checking={checking} setChecking={setChecking} sessions={sessions} resumeTab={tab => control.current?.resume(tab)}
        local={{ name: localName, retrying: account.retrying || offline, sharing: active }}
        home={home} refresh={refresh} choose={number => control.current?.choose(number)} open={(request, title) => control.current?.open(request, title)} />
      <div id="home" hidden={page !== 'home'}>
        <Sharing data={snapshot} signedIn={!!account.authenticated} server={account.server} offline={offline} computer={computer} display={display}
          refresh={refresh} pinned={boot.pinned} starting={starting} setStarting={setStarting} />
        <Control ref={control} devices={stale || account.retrying || offline ? [] : rows} computer={computer} enabled={enabled} visible={enabled && page === 'home'}
          checking={checking} canOpen={canOpen} home={home} setSessions={setSessions} chooseShare={id => id ? directory.current?.connect(id) : select('device')} refresh={refresh} />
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
