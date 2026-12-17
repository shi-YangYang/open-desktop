import { Activity } from 'lucide-react'
import { bytes, type Traffic } from '../model'
import { windowMs, type Sample } from './samples'

const directions = [
  { key: 'toViewer', label: '发往控制端' },
  { key: 'toHost', label: '发往被控端' },
] as const
const ticks = ['2 分钟前', '90 秒前', '1 分钟前', '30 秒前', '现在']

function plot(samples: Sample[], direction: keyof Traffic, max: number, now: number) {
  const x = (time: number) => (1 - (now - time) / windowMs) * 1000
  const segments: string[] = []
  let path = ''
  for (const [i, sample] of samples.entries()) {
    if (sample.rate) {
      const y = 160 - 160 * sample.rate[direction] / max
      // The first measurement describes the interval since the baseline.
      if (!path) path = `M${x(samples[i - 1]?.time ?? sample.time)} ${y}`
      path += ` L${x(sample.time)} ${y}`
    } else if (path) {
      segments.push(path)
      path = ''
    }
  }
  if (path) segments.push(path)
  return segments.join(' ')
}

export function TrafficChart({ samples }: { samples: Sample[] }) {
  const latest = samples.at(-1)!
  const peak = Math.max(4, ...samples.flatMap(s => s.rate ? [s.rate.toViewer, s.rate.toHost] : []))
  const max = 2 ** Math.ceil(Math.log2(peak))

  return (
    <section className="card traffic">
      <div className="section-head">
        <h2>中转速率</h2>
        <small><Activity size={15} aria-hidden />最近 2 分钟 · 每 5 秒刷新</small>
      </div>
      <div className="legend">
        {directions.map(({ key, label }) => (
          <div key={key} className={key}>
            <span>{label}</span>
            <strong>{latest.rate ? bytes(latest.rate[key]) + '/s' : '采样中'}</strong>
          </div>
        ))}
      </div>
      <div className="chart" role="img" aria-label="最近 2 分钟双向中转速率，直连流量不计入">
        <div className="axis-y">
          {[4, 3, 2, 1, 0].map(n => <span key={n}>{n ? bytes(max * n / 4) + '/s' : '0'}</span>)}
        </div>
        <svg viewBox="0 0 1000 160" preserveAspectRatio="none" aria-hidden>
          <path className="grid" d="M0 0H1000M0 40H1000M0 80H1000M0 120H1000M0 160H1000" />
          {directions.map(({ key }) => (
            <path key={key} className={key} d={plot(samples, key, max, latest.time)} />
          ))}
        </svg>
        <div className="axis-x">{ticks.map(t => <span key={t}>{t}</span>)}</div>
      </div>
    </section>
  )
}
