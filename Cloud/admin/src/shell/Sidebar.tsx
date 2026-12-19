import { LogOut, Server, UserRound } from 'lucide-react'
import { Brand } from '../ui/Brand'
import { Button } from '@ui'
import { activePage, views, type View } from './navigation'

export function Sidebar({ view, total, version, loginUntil, logout, busy }: {
  view: View
  total: number
  loginUntil: string
  version: string
  logout: () => void
  busy: boolean
}) {
  return (
    <aside className="sidebar rail">
      <Brand />
      <nav aria-label="管理后台">
        {(Object.keys(views) as (keyof typeof views)[]).map(name => {
          const { icon: Icon, title } = views[name]
          return (
            <a key={name} className="nav-item" href={'#' + name}
              aria-current={name === activePage(view) ? 'page' : undefined}>
              <Icon size={19} aria-hidden />{title}
              {name === 'sessions' && total > 0 && <span className="nav-count">{total}</span>}
            </a>
          )
        })}
      </nav>
      <div className="service">
        <span><Server size={16} aria-hidden />中转服务 <b>v{version}</b></span>
        <small>{location.host}</small>
      </div>
      <div className="rail-account">
        <span className="avatar"><UserRound size={18} aria-hidden /></span>
        <div><strong>管理员</strong><small>{loginUntil} 到期</small></div>
        <Button id="logout" variant="ghost" className="icon-button" title="退出登录"
          aria-label="退出登录" onClick={logout} busy={busy}>
          {!busy && <LogOut size={17} aria-hidden />}
        </Button>
      </div>
    </aside>
  )
}
