import { states, type Session, type SessionState } from '../model'

const order = Object.keys(states) as SessionState[]

export function SessionMix({ sessions }: { sessions: Session[] }) {
  const total = sessions.length
  const counts = { connected: 0, waiting: 0, paired: 0, reconnecting: 0 }
  for (const session of sessions) counts[session.state]++
  let start = 0
  const slices = order.map(state => {
    const count = counts[state]
    const size = total ? count * 100 / total : 0
    const offset = start
    start += size
    return { state, count, size, offset }
  })

  return (
    <section className="card session-mix">
      <div className="section-head"><h2>会话状态</h2></div>
      <div className="distribution">
        <div className="donut">
          <svg viewBox="0 0 120 120" aria-hidden>
            <circle cx="60" cy="60" r="51" />
            {slices.filter(s => s.size > 0).map(({ state, size, offset }) => (
              <circle key={state} data-state={state} cx="60" cy="60" r="51" pathLength={100}
                strokeDasharray={`${size} 100`} strokeDashoffset={-offset} />
            ))}
          </svg>
          <div><strong>{total}</strong><small>全部会话</small></div>
        </div>
        <dl>
          {slices.map(({ state, count }) => (
            <div key={state} data-state={state}>
              <dt>{states[state]}</dt><dd>{count}</dd>
            </div>
          ))}
        </dl>
      </div>
    </section>
  )
}
