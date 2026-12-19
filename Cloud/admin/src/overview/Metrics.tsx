import { ArrowDownUp, PackageCheck } from 'lucide-react'
import { bytes, platforms, uptime, type Overview } from '../model'

function Value({ text }: { text: string }) {
  return (
    <dd>
      {text.split(' ').map((part, i) => /^\d/.test(part)
        ? <strong key={i}>{part}</strong>
        : <span key={i}>{part}</span>)}
    </dd>
  )
}

export function Metrics({ data }: { data: Overview }) {
  const targets = Object.keys(platforms)
  const live = targets.filter(target => data.releases.some(r => r.live && r.manifest.target === target))
  return (
    <dl className="metrics">
      <div className="card metric uptime">
        <dt>服务运行时间</dt>
        <Value text={uptime(data)} />
      </div>
      <div className="card metric">
        <dt title="仅统计本次服务启动后的中转流量，不含直连数据">本次中转流量 <span><ArrowDownUp size={19} aria-hidden /></span></dt>
        <Value text={bytes(data.toViewer + data.toHost)} />
      </div>
      <div className="card metric">
        <dt>已发布平台 <span><PackageCheck size={19} aria-hidden /></span></dt>
        <dd><strong>{live.length}</strong><span>/ {targets.length}</span></dd>
      </div>
    </dl>
  )
}
