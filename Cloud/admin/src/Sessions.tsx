import { useState } from 'react'
import { ChevronRight, Monitor, MonitorOff } from 'lucide-react'
import { bytes, states, when, type Session, type SessionState } from './model'
import { Button, Status } from './ui'

const tones = { connected: 'success', waiting: 'warning', paired: 'info', reconnecting: 'warning' } as const
const filters = { all: '全部', ...states }
type Filter = keyof typeof filters

interface SessionsProps {
  sessions: Session[]
  recent: boolean
  onEnd: (id: string) => void
}

export function sessionLabel(id: string) {
  return id.slice(0, 8).toUpperCase()
}

export function Sessions({ sessions, recent, onEnd }: SessionsProps) {
  const [filter, setFilter] = useState<Filter>('all')
  const filtered = recent ? sessions.slice(0, 5) : sessions.filter(s => filter === 'all' || s.state === filter)
  const count = (state: 'all' | SessionState) => state === 'all'
    ? sessions.length : sessions.filter(s => s.state === state).length

  return (
    <section className="card records">
      <div className="section-head">
        {recent ? (
          <>
            <h2>最近会话</h2>
            <a href="#sessions" className="all-sessions">查看全部 <ChevronRight size={16} aria-hidden /></a>
          </>
        ) : (
          <div className="filters" role="group" aria-label="按会话状态筛选">
            {(Object.keys(filters) as Filter[]).map(state => (
              <Button key={state} variant="ghost" aria-pressed={filter === state} onClick={() => setFilter(state)}>
                {filters[state]}<span>{count(state)}</span>
              </Button>
            ))}
          </div>
        )}
      </div>
      {filtered.length === 0 ? (
        <div className="empty">
          <span><MonitorOff size={25} aria-hidden /></span>
          {sessions.length === 0 ? (
            <><strong>暂无远程会话</strong><small>被控电脑开启共享后，会话将显示在这里。</small></>
          ) : <strong>暂无{filters[filter]}会话</strong>}
        </div>
      ) : (
        <table className="session-table" aria-label={recent ? '最近会话' : '远程会话'}>
          <thead>
            <tr>
              <th>会话编号</th><th>状态</th><th>创建时间</th><th>到期时间</th><th>中转流量</th><th>操作</th>
            </tr>
          </thead>
          <tbody>
            {filtered.map(s => (
              <tr key={s.id}>
                <th scope="row"><div className="session-id"><Monitor size={17} aria-hidden />{sessionLabel(s.id)}</div></th>
                <td>
                  <Status tone={tones[s.state]}>{states[s.state]}</Status>
                  {!!s.reconnects && <small className="recoveries">已恢复 {s.reconnects} 次</small>}
                </td>
                <td data-title="创建时间"><time dateTime={s.created}>{when(s.created)}</time></td>
                <td data-title={s.state === 'reconnecting' ? '重连截止' : '到期时间'}><time dateTime={s.expires}>{when(s.expires)}</time></td>
                <td data-title="中转流量">{bytes(s.toViewer + s.toHost)}</td>
                <td><Button variant="remove" onClick={() => onEnd(s.id)}>结束</Button></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
