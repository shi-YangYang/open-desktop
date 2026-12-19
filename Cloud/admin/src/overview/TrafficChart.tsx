import { bytes, type Traffic } from '../model'
import { windowMs, type Sample } from './samples'

const directions = [
  { key: 'toViewer', label: '发往主控端' },
  { key: 'toHost', label: '发往被控端' },
] as const
const ticks = ['2 分钟前', '90 秒前', '1 分钟前', '30 秒前', '现在']

// Each discontinuity ends both the line and its fill. Missing samples
// are not measurements of zero throughput.
function plot(samples: Sample[], direction: keyof Traffic, max: number, now: number) {
  const x = (time: number) => (1 - (now - time) / windowMs) * 1000
  const segments: { start: number; end: number; path: string }[] = []
  for (const [i, sample] of samples.entries()) {
    if (!sample.rate) continue
    const y = 160 - 160 * sample.rate[direction] / max
    const previous = samples[i - 1]
    if (!previous?.rate) {
      const start = x(previous?.time ?? sample.time)
      segments.push({ start, end: start, path: `M${start} ${y}` })
    }
    const current = segments.at(-1)!
    current.end = x(sample.time)
    current.path += ` L${current.end} ${y}`
  }
  return segments
}

export function TrafficChart({ samples }: { samples: Sample[] }) {
  const latest = samples.at(-1)!
  const peak = Math.max(4, ...samples.flatMap(s => s.rate ? [s.rate.toViewer, s.rate.toHost] : []))
  const max = 2 ** Math.ceil(Math.log2(peak))
  const series = directions.map(({ key }) => ({ key, segments: plot(samples, key, max, latest.time) }))

  return (
    <section className="card traffic">
      <div className="section-head">
        <h2>中转速率</h2>
        <small>最近 2 分钟 · 每 5 秒刷新</small>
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
          <defs>
            {directions.map(({ key }) => (
              <linearGradient key={key} id={key} className={key} gradientUnits="userSpaceOnUse" x1="0" x2="0" y1="0" y2="160">
                <stop stopColor="currentColor" stopOpacity=".23" />
                <stop offset="1" stopColor="currentColor" stopOpacity=".015" />
              </linearGradient>
            ))}
          </defs>
          <path className="grid" d="M0 0H1000M0 40H1000M0 80H1000M0 120H1000M0 160H1000" />
          {series.map(({ key, segments }) => (
            <g key={key} className={key}>
              {segments.map(({ start, end, path }) => (
                <g key={start}>
                  <path fill={`url(#${key})`} d={`${path} L${end} 160 H${start} Z`} />
                  <path className="trace" d={path} />
                </g>
              ))}
            </g>
          ))}
        </svg>
        <div className="axis-x">{ticks.map(t => <span key={t}>{t}</span>)}</div>
      </div>
    </section>
  )
}
