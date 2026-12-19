import { LogOut, Server } from 'lucide-react'
import { Brand } from '../ui/Brand'
import { Button } from '../ui'
import { activePage, views, type View } from './navigation'

export function Sidebar({ view, version, loginUntil, logout, busy }: {
  view: View
  loginUntil: string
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
        <small>后台登录至 {loginUntil}</small>
      </div>
      <Button id="logout" variant="ghost" onClick={logout} busy={busy}>
        {!busy && <LogOut size={17} aria-hidden />}退出登录
      </Button>
    </aside>
  )
}
