import { useState } from 'preact/hooks'

// Small components several pages use (docs/design.md, "Components").

/** Confirm: a button that asks again in place ("Really …? Yes / No"). */
export function Confirm(p: { label: string; ask: string; busy: boolean; onYes: () => void; ghost?: boolean }) {
  const [asking, setAsking] = useState(false)
  if (!asking)
    return (
      <button class={p.ghost ? 'ghost' : 'danger'} disabled={p.busy} onClick={() => setAsking(true)}>
        {p.label}
      </button>
    )
  return (
    <span class="confirm" role="group">
      <span class="small">{p.ask}</span>
      <button
        class="danger"
        disabled={p.busy}
        onClick={() => {
          setAsking(false)
          p.onYes()
        }}
      >
        Yes
      </button>
      <button class="ghost" onClick={() => setAsking(false)}>
        No
      </button>
    </span>
  )
}
