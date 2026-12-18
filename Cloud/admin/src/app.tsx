import { useEffect, useState, useSyncExternalStore } from 'react'
import { createRoot } from 'react-dom/client'
import {
  ClipboardList, Clock3, CloudOff, Laptop, LayoutDashboard, LogOut, Monitor, Plus, RefreshCw, Server, Settings,
} from 'lucide-react'
import { ConfirmLogin, LoginPolicy } from './settings/LoginPolicy'
import { AccessDialog, Devices } from './enterprise/Devices'
import { Audit } from './enterprise/Audit'
import type { AccessChange, Command, LoginChange, Removal } from './model'
import { useAdmin } from './useAdmin'
import { Button, Message, Spinner, Status } from './ui'
import { Brand } from './ui/Brand'
import { Login } from './Login'
import { Metrics } from './overview/Metrics'
import { TrafficChart } from './overview/TrafficChart'
import { Sessions } from './Sessions'
import { Confirm } from './Confirm'
import { Releases } from './releases/Releases'
import { Publish } from './releases/Publish'

const views = {
  overview: { title: '总览', icon: LayoutDashboard },
  sessions: { title: '远程会话', icon: Monitor },
  devices: { title: '设备权限', icon: Laptop },
  audit: { title: '操作审计', icon: ClipboardList },
  settings: { title: '设置', icon: Settings },
}
type View = keyof typeof views | 'releases'
const activePage = (view: View) => view === 'releases' ? 'settings' : view
type Panel = AccessChange | Removal | LoginChange | { kind: 'publish' }
type Admin = ReturnType<typeof useAdmin>

function subscribe(listener: () => void) {
  window.addEventListener('hashchange', listener)
  return () => window.removeEventListener('hashchange', listener)
}

function currentView(): View {
  const view = location.hash.slice(1)
  return view === 'releases' || Object.hasOwn(views, view) ? view as View : 'overview'
}

function Sidebar({ view, version, loginUntil, logout, busy }: {
  view: View
  loginUntil?: string
  version: string
  logout: () => void
  busy: boolean
}) {
  return (
    <aside className="sidebar">
      <Brand />
      <nav aria-label="管理后台">
        {(Object.keys(views) as (keyof typeof views)[]).map(name => {
          const { icon: Icon, title } = views[name]
          return (
            <a key={name} href={'#' + name} aria-current={name === activePage(view) ? 'page' : undefined}>
              <Icon size={18} aria-hidden />{title}
            </a>
          )
        })}
      </nav>
      <div className="service">
        <span><Server size={17} aria-hidden />中转服务 v{version}</span>
        <small>{location.host}</small>
        {loginUntil && <small>后台登录至 {loginUntil}</small>}
      </div>
      <Button id="logout" variant="ghost" onClick={logout} busy={busy}>
        {!busy && <LogOut size={17} aria-hidden />}退出登录
      </Button>
    </aside>
  )
}

const notices = { access: '接入范围已更新', policy: '设备权限已保存', revoke: '绑定已解除', dingtalk: '登录设置已保存', end: '会话已结束', withdraw: '版本已下架', publish: '新版本已发布' }
const time = new Intl.DateTimeFormat('zh-CN', { timeStyle: 'medium', hour12: false })

function Workspace({ admin, view }: { admin: Admin; view: View }) {
  const { screen, submit, refresh, refreshing, busy, error, clearError } = admin
  const [dialog, setDialog] = useState<Panel>()
  const [notice, setNotice] = useState('')

  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(''), 3200)
    return () => window.clearTimeout(timer)
  }, [notice])

  if (screen.kind !== 'ready') return null
  const { data, samples, stale } = screen
  const overview = view === 'overview'

  function show(panel?: Panel) {
    clearError()
    setNotice('')
    setDialog(panel)
  }

  async function apply(action: Exclude<Command, { kind: 'login' | 'logout' }>) {
    if (await submit(action)) {
      setDialog(undefined)
      setNotice(notices[action.kind])
    }
  }

  const loginUntil = data.adminExpiresAt && screen.deadline !== undefined
    ? time.format(new Date(data.adminExpiresAt)) : undefined
  const warning = !busy && loginUntil && screen.deadline !== undefined && screen.deadline - Date.now() <= 300_000
    ? '后台登录将在 ' + loginUntil + ' 到期，请及时保存。客户端登录不受影响。' : undefined
  const dialogProps = { busy, error, warning, close: () => show() }
  return (
    <div className="console">
      <Sidebar view={view} version={data.version} loginUntil={loginUntil} busy={busy && !dialog} logout={() => submit({ kind: 'logout' })} />
      <main className="workspace" inert={busy && !dialog}>
        <header>
          <div className="page-title">
            <h1>{views[activePage(view)].title}</h1>
            <Status tone={stale ? 'warning' : 'success'}>{stale ? '同步失败' : '服务在线'}</Status>
          </div>
          <div className="toolbar">
            <small><Clock3 aria-hidden size={14} />{time.format(new Date(data.now))} 更新</small>
            <Button
              id="reload" className="icon-button" aria-label={stale ? '重新刷新' : '刷新'} title="刷新"
              onClick={() => refresh('manual')} busy={refreshing}
            >
              {!refreshing && <RefreshCw aria-hidden size={16} />}
            </Button>
            {view === 'releases' && (
              <Button variant="primary" id="add" onClick={() => show({ kind: 'publish' })}>
                <Plus size={17} aria-hidden />发布版本
              </Button>
            )}
          </div>
        </header>
        {stale && <Message type="warning">未能刷新，当前显示的是上次数据。请检查网络后重试。</Message>}
        {!dialog && warning && <Message type="warning">{warning}</Message>}
        {!dialog && <Message type="error">{error}</Message>}
        {overview && <><Metrics data={data} /><TrafficChart samples={samples} /></>}
        {activePage(view) === 'settings' && (
          <nav className="settings-tabs" aria-label="设置分类">
            <a href="#settings" aria-current={view === 'settings' ? 'page' : undefined}>登录管理</a>
            <a href="#releases" aria-current={view === 'releases' ? 'page' : undefined}>客户端更新</a>
          </nav>
        )}
        {view === 'devices' && (data.directory
          ? <Devices directory={data.directory} review={show} stale={stale} />
          : !stale && <Spinner />)}
        {view === 'audit' && (data.audit ? <Audit log={data.audit} /> : !stale && <Spinner />)}
        {view === 'settings' && (
          <LoginPolicy key={String(data.dingtalk.enabled) + ':' + data.dingtalk.corpId} data={data.dingtalk} review={show} />
        )}
        {view === 'releases' && <Releases data={data} withdraw={show} />}
        {(overview || view === 'sessions') && <Sessions sessions={data.sessions} recent={overview} onEnd={id => show({ kind: 'end', id })} />}
        {overview && <small className="caption">仅统计本次服务启动后的中转流量，不含直连数据。</small>}
      </main>
      {notice && <div className="toast"><Message type="success">{notice}</Message></div>}
      {dialog && (dialog.kind === 'publish'
        ? <Publish {...dialogProps} releases={data.releases} clearError={clearError} publish={apply} />
        : dialog.kind === 'dingtalk'
          ? <ConfirmLogin {...dialogProps} action={dialog}
              changed={dialog.revision !== data.dingtalk.revision} proceed={() => apply(dialog)} />
          : dialog.kind === 'end' || dialog.kind === 'withdraw'
            ? <Confirm {...dialogProps} action={dialog} proceed={() => apply(dialog)} />
            : <AccessDialog {...dialogProps} action={dialog} directory={data.directory}
                stale={stale} proceed={apply} />)}
    </div>
  )
}

function App() {
  const admin = useAdmin()
  const { screen, error, clearError, busy, refresh, submit } = admin
  const view = useSyncExternalStore(subscribe, currentView)

  useEffect(() => {
    const title = screen.kind === 'ready' ? views[activePage(view)].title : screen.kind === 'login' ? '管理员登录' : '管理后台'
    document.title = title + ' · spark-sharkode'
  }, [view, screen.kind])

  if (screen.kind === 'ready') return <Workspace admin={admin} view={view} />
  if (screen.kind === 'login') {
    return <Login busy={busy} error={error} clearError={clearError} login={key => submit({ kind: 'login', key })} />
  }
  return (
    <main className="entry">
      {screen.kind === 'loading'
        ? <div className="loading" role="status"><Spinner />正在连接管理服务…</div>
        : <div className="offline card">
            <CloudOff size={28} aria-hidden />
            <Message type="error">无法连接管理服务，请检查网络后重试。</Message>
            <Button onClick={() => refresh('start')}>重试</Button>
          </div>}
    </main>
  )
}

createRoot(document.getElementById('root')!).render(<App />)
