import type { Overview, Traffic } from '../model'

export const windowMs = 120_000

export interface Sample {
  time: number
  boot: string
  total: Traffic
  rate?: Traffic
}

// 仅由同一次服务启动的连续计数算速率。轮询中断时留下空白，不补零或连线。
export function record(samples: Sample[], data: Overview): Sample[] {
  const { now, started: boot, toViewer, toHost } = data
  const time = Date.parse(now)
  const next: Sample = { time, boot, total: { toViewer, toHost } }
  const last = samples.at(-1)
  if (!last || last.boot !== boot || time < last.time) return [next]
  const elapsed = (time - last.time) / 1000
  if (elapsed < 1) return samples
  if (elapsed <= 15) {
    next.rate = {
      toViewer: Math.max(0, toViewer - last.total.toViewer) / elapsed,
      toHost: Math.max(0, toHost - last.total.toHost) / elapsed,
    }
  }
  return [...samples.filter(s => time - s.time <= windowMs), next]
}
