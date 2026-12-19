import { useEffect, useLayoutEffect, useState } from 'react'
import { Clock3, Plus, RefreshCw } from 'lucide-react'
import { Sidebar } from './Sidebar'
import { activePage, views } from './navigation'
import { ConfirmLogin, LoginPolicy } from '../settings/LoginPolicy'
import { AccessDialog, Devices } from '../enterprise/Devices'
import { Audit } from '../enterprise/Audit'
import type { AccessChange, Command, LoginChange, Removal } from '../model'
import type { Dashboard, useAdmin } from '../useAdmin'
import { Button, Message, Spinner, Status } from '@ui'
import { Metrics } from '../overview/Metrics'
import { SessionMix } from '../overview/SessionMix'
import { TrafficChart } from '../overview/TrafficChart'
import { Sessions } from '../Sessions'
import { Confirm } from '../Confirm'
import { Releases } from '../releases/Releases'
import { Publish } from '../releases/Publish'

type Panel = AccessChange | Removal | LoginChange | { kind: 'publish' }
type WorkspaceProps = ReturnType<typeof useAdmin> & { screen: Dashboard }

const notices = { access: '接入范围已更新', policy: '设备权限已保存', revoke: '绑定已解除', dingtalk: '登录设置已保存', end: '会话已结束', withdraw: '版本已下架', publish: '新版本已发布' }
const time = new Intl.DateTimeFormat('zh-CN', { timeStyle: 'medium', hour12: false })

export function Workspace({ screen, view, submit, reload, refreshing, busy, error, clearError }: WorkspaceProps) {
  const [dialog, setDialog] = useState<Panel>()
  const [notice, setNotice] = useState('')

  useLayoutEffect(() => {
    window.scrollTo(0, 0)
  }, [view])

  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(''), 3200)
    return () => window.clearTimeout(timer)
  }, [notice])

  const { data, samples, syncError } = screen
  const overview = view === 'overview'
  const missing = view === 'devices' && !data.directory || view === 'audit' && !data.audit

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

  const loginUntil = time.format(new Date(data.adminExpiresAt))
  const warning = !busy && screen.deadline - Date.now() <= 300_000
    ? '管理员登录将于 ' + loginUntil + ' 到期，请及时保存。' : undefined
  const dialogProps = { busy, error, warning, close: () => show() }
  return (
    <div className="console">
      <Sidebar view={view} total={data.sessions.length} version={data.version} loginUntil={loginUntil} busy={busy && !dialog} logout={() => submit({ kind: 'logout' })} />
      <main className="workspace" inert={busy && !dialog}>
        <header>
          <div className="page-title">
            <h1>{views[activePage(view)].title}</h1>
            <Status tone={syncError ? 'warning' : 'success'}>{syncError ? '同步失败' : '服务在线'}</Status>
          </div>
          <div className="toolbar">
            <small><Clock3 aria-hidden size={14} />更新于 {time.format(new Date(data.now))}</small>
            <Button
              id="reload" className="icon-button" aria-label="刷新" title="刷新"
              onClick={reload} busy={refreshing}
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
        {syncError && (
          <div className="sync-error">
            <Message type="warning">{syncError}</Message>
            <Button busy={refreshing} onClick={reload}>重试</Button>
          </div>
        )}
        {!dialog && warning && <Message type="warning">{warning}</Message>}
        {!dialog && <Message type="error">{error}</Message>}
        {overview && <>
          <Metrics data={data} />
          <div className="overview-charts">
            <TrafficChart samples={samples} />
            <SessionMix sessions={data.sessions} />
          </div>
        </>}
        {activePage(view) === 'settings' && (
          <nav className="settings-tabs" aria-label="设置分类">
            <a href="#settings" aria-current={view === 'settings' ? 'page' : undefined}>登录管理</a>
            <a href="#releases" aria-current={view === 'releases' ? 'page' : undefined}>客户端更新</a>
          </nav>
        )}
        {missing && !syncError && <Spinner />}
        {view === 'devices' && data.directory && (
          <Devices directory={data.directory} review={show} stale={!!syncError} />
        )}
        {view === 'audit' && data.audit && <Audit log={data.audit} />}
        {view === 'settings' && (
          <LoginPolicy key={data.dingtalk.revision} data={data.dingtalk} review={show} />
        )}
        {view === 'releases' && <Releases data={data} withdraw={show} />}
        {(overview || view === 'sessions') && <Sessions sessions={data.sessions} recent={overview} onEnd={id => show({ kind: 'end', id })} />}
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
                stale={!!syncError} proceed={apply} />)}
    </div>
  )
}
