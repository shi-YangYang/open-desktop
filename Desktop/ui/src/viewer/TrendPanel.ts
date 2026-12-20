import { elements, type Find } from '../dom'

type Usage = { elapsedSec: number; receivedBytes: number }
export type Statistics = Usage & { rtt: number; fps: number; kbps: number }

// Only use existing per-session telemetry. Missing echoes are not zero RTT,
// and a static desktop must not be diagnosed as a bad network by its FPS.
class SessionTrend {
  samples: (Statistics & { time: number })[] = []
  add({ rtt, fps, kbps, elapsedSec, receivedBytes }: Statistics, time: number) {
    if (![rtt, fps, kbps].every(Number.isSafeInteger) || rtt < -1 || fps < 0 || kbps < 0) return false
    this.samples.push({ rtt, fps, kbps, time, elapsedSec, receivedBytes })
    while (this.samples.length > 64 || time - this.samples[0]!.time >= 60000) this.samples.shift()
    return true
  }
  snapshot(now: number) {
    const last = this.samples.at(-1)
    if (!last || now - last.time >= 4000) return null
    const series = this.samples.filter((s) => now - s.time < 60000)
    const recent = series.slice(-5).filter((s) => now - s.time < 8000)
    const valid = recent.filter((s) => s.rtt >= 0).map((s) => s.rtt)
    let state = '采样中',
      warning = false
    if (recent.length >= 4) {
      if (recent.length - valid.length >= 3) state = '回报不足'
      else if (valid.filter((n) => n >= 150).length >= 3) state = '延迟偏高'
      else if (valid.length >= 4) state = Math.max(...valid) - Math.min(...valid) >= 100 ? '延迟波动' : '延迟平稳'
      warning = state !== '采样中' && state !== '延迟平稳'
    }
    const times = series
      .map((s) => s.rtt)
      .filter((n) => n >= 0)
      .sort((a, b) => a - b)
    const avg = (k: 'fps' | 'kbps') => Math.round(series.reduce((n, s) => n + s[k], 0) / series.length)
    return {
      series,
      last,
      state,
      warning,
      recent: recent.length,
      high: times.filter((ms) => ms >= 150).length,
      valid: times.length,
      p95: times[Math.ceil(times.length * 0.95) - 1],
      ceiling: Math.max(100, Math.ceil((times.at(-1) || 0) / 50) * 50),
      fps: avg('fps'),
      kbps: avg('kbps'),
    }
  }
}

function usageLabel(usage?: Usage) {
  if (!usage) return ''
  let { elapsedSec: sec, receivedBytes: bytes } = usage
  if (![sec, bytes].every((n) => Number.isSafeInteger(n) && n >= 0)) return ''
  const time = [Math.floor(sec / 3600), Math.floor(sec / 60) % 60, sec % 60]
    .map((n) => String(n).padStart(2, '0'))
    .join(':')
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let index = 0
  while (bytes >= 1000 && index < units.length - 1) {
    bytes /= 1000
    index++
  }
  return '本次连接 ' + time + ' · 已接收 ' + bytes.toFixed(index ? 2 : 0) + ' ' + units[index]
}

export class TrendPanel {
  readonly button: HTMLButtonElement
  readonly panel: HTMLDialogElement
  private expiry?: number
  private series!: SessionTrend

  constructor(find: Find, release: () => void) {
    this.button = find<HTMLButtonElement>('.stats')
    this.panel = find<HTMLDialogElement>('.trend')
    this.panel.querySelector('button')!.onclick = () => this.panel.close()
    this.button.onclick = () => {
      release()
      this.panel.showModal()
      this.render()
    }
    this.reset()
  }
  reset() {
    clearTimeout(this.expiry)
    this.series = new SessionTrend()
    if (this.panel.open) this.panel.close()
    this.button.hidden = true
    this.button.textContent = ''
  }
  update(sample: Statistics) {
    if (!this.series.add(sample, performance.now())) return
    clearTimeout(this.expiry)
    this.expiry = setTimeout(() => this.render(), 4001)
    this.button.hidden = false
    this.render()
  }
  render() {
    const s = this.series.snapshot(performance.now())
    const speed = (n: number) => (n >= 1000 ? (n / 1000).toFixed(2) + ' Mbps' : n + ' kbps')
    const text = !s
      ? '暂无新采样'
      : (s.warning ? s.state + ' · ' : '') +
        (s.last.rtt < 0 ? '—' : s.last.rtt + ' ms') +
        ' · ' +
        s.last.fps +
        ' FPS · ↓ ' +
        speed(s.last.kbps)
    this.button.textContent = text
    this.button.setAttribute('aria-label', '网络详情：' + text)
    this.button.toggleAttribute('data-warning', !!s?.warning)
    if (!this.panel.open) return
    const el = elements(this.panel)
    el('strong').textContent = s ? '近 ' + s.recent + ' 次 · ' + s.state : '暂无新采样'
    el('strong').toggleAttribute('data-warning', !!s?.warning)
    el('.scale').textContent = s ? '操作往返 · 0–' + s.ceiling + ' ms' : '等待下一次回报'
    el('.sample-count').textContent = s
      ? '最近 60 秒 · 有效 ' + s.valid + ' / ' + s.series.length + ' 次 · ≥150 ms：' + s.high + ' 次'
      : ''
    el('.p95').textContent = s?.p95 == null ? '—' : s.p95 + ' ms'
    el('.avg-fps').textContent = s ? s.fps + ' FPS' : '—'
    el('.avg-speed').textContent = s ? speed(s.kbps) : '—'
    const usage = el('.usage')
    usage.textContent = usageLabel(s?.last)
    usage.hidden = !usage.textContent
    let previous,
      path = ''
    if (s)
      for (const point of s.series) {
        if (point.rtt < 0) {
          previous = null
          continue
        }
        const x = 300 - (296 * (s.last.time - point.time)) / 60000,
          y = 66 - (60 * point.rtt) / s.ceiling
        path +=
          (previous && point.time - previous.time <= 2500 ? 'L' : 'M') + x.toFixed(1) + ' ' + y.toFixed(1) + 'l0 0 '
        previous = point
      }
    el('path').setAttribute('d', path.trim())
  }
}
