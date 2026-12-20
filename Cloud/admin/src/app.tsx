import { useEffect } from 'react'
import { createRoot } from 'react-dom/client'
import { CloudOff } from 'lucide-react'
import { activePage, views } from './shell/navigation'
import { Workspace } from './shell/Workspace'
import { Login } from './Login'
import { Button, Message, Messages, Spinner } from '@ui'
import { useAdmin } from './useAdmin'

function App() {
  const { screen, ...admin } = useAdmin()
  const { view, error, clearError, busy, reload, submit } = admin

  useEffect(() => {
    const title = screen.kind === 'ready' ? views[activePage(view)].title : screen.kind === 'login' ? '管理员登录' : '管理后台'
    document.title = title + ' · Open Desktop'
  }, [view, screen.kind])

  if (screen.kind === 'ready') return <Workspace key={view} screen={screen} {...admin} />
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
            <Button onClick={reload}>重新连接管理服务</Button>
          </div>}
    </main>
  )
}

createRoot(document.getElementById('root')!).render(<><Messages /><App /></>)
