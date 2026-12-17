import { ArrowDownUp, Clock3, MonitorCheck, ScanLine } from 'lucide-react'
import { bytes, uptime, type Overview } from '../model'

export function Metrics({ data }: { data: Overview }) {
  const connected = data.sessions.filter(s => s.state === 'connected').length
  const waiting = data.sessions.filter(s => s.state === 'waiting').length
  const metrics = [
    { name: '已连接会话', value: connected, icon: MonitorCheck, color: 'green' },
    { name: '待配对会话', value: waiting, icon: ScanLine, color: 'blue' },
    { name: '累计中转流量', value: bytes(data.toViewer + data.toHost), icon: ArrowDownUp, color: 'violet' },
    { name: '服务运行时间', value: uptime(data), icon: Clock3, color: 'orange' },
  ]

  return (
    <dl className="metrics">
      {metrics.map(({ name, value, icon: Icon, color }) => (
        <div className={`card metric ${color}`} key={name}>
          <dt>{name}<span><Icon size={18} aria-hidden /></span></dt>
          <dd>
            {String(value).split(' ').map((part, i) => !isNaN(Number(part.replaceAll(',', '')))
              ? <strong key={i}>{part}</strong>
              : <span key={i}>{part}</span>)}
          </dd>
        </div>
      ))}
    </dl>
  )
}
