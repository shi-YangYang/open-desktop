import { ClipboardList, Laptop, LayoutDashboard, Monitor, Settings } from 'lucide-react'

export const views = {
  overview: { title: '服务总览', icon: LayoutDashboard },
  sessions: { title: '远程会话', icon: Monitor },
  devices: { title: '设备权限', icon: Laptop },
  audit: { title: '操作审计', icon: ClipboardList },
  settings: { title: '设置', icon: Settings },
}
export type View = keyof typeof views | 'releases'
export const activePage = (view: View) => view === 'releases' ? 'settings' : view

export function currentView(): View {
  const view = location.hash.slice(1)
  return view === 'releases' || Object.hasOwn(views, view) ? view as View : 'overview'
}
