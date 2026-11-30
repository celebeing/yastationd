import { useEffect, useRef, useState } from 'preact/hooks'
import * as api from './api'
import type { Peer } from './api'
import { errText, saveBlob } from './util'

// The Log tab: the daemon's and the system's log, the diagnostics archive.

export function LogTab({ peer, base }: { peer: Peer; base: string }) {
  const [source, setSource] = useState('daemon')
  const [lines, setLines] = useState(300)
  const [follow, setFollow] = useState(true)
  const [filter, setFilter] = useState('')
  const [text, setText] = useState<string[]>([])
  const [err, setErr] = useState('')
  const box = useRef<HTMLPreElement>(null)

  useEffect(() => {
    let stop = false
    const load = () =>
      api.log(peer.id, base, source, lines).then(
        (r) => {
          if (stop) return
          setErr('')
          setText(r.lines)
        },
        (e) => !stop && setErr(errText(e)),
      )
    load()
    const t = follow ? setInterval(load, 3000) : undefined
    return () => {
      stop = true
      if (t) clearInterval(t)
    }
  }, [peer.id, base, source, lines, follow])

  const f = filter.trim().toLowerCase()
  const shown = f ? text.filter((l) => l.toLowerCase().includes(f)) : text
  useEffect(() => {
    const b = box.current
    if (b && follow) b.scrollTop = b.scrollHeight
  }, [shown.length, follow, text])

  const cls = (l: string) => (/level=ERROR|\berror\b|panic|fail/i.test(l) ? 'lerr' : /level=WARN|warn/i.test(l) ? 'lwarn' : '')
  return (
    <section class="card">
      <div class="row">
        <select aria-label="Log" value={source} onChange={(e) => setSource(e.currentTarget.value)}>
          <option value="daemon">yastationd</option>
          <option value="system">system (kernel, drivers)</option>
        </select>
        <select aria-label="Lines" value={String(lines)} onChange={(e) => setLines(+e.currentTarget.value)}>
          {[100, 300, 1000, 2000].map((n) => (
            <option value={String(n)}>{n} lines</option>
          ))}
        </select>
        <input type="text" aria-label="Filter the lines" placeholder="filter" value={filter} onInput={(e) => setFilter(e.currentTarget.value)} />
        <label class="inline small">
          <input type="checkbox" checked={follow} onChange={(e) => setFollow(e.currentTarget.checked)} /> follow
        </label>
        <span class="muted small">
          {shown.length}
          {f ? ` of ${text.length}` : ''} lines
        </span>
      </div>
      {err && <p class="err">{err}</p>}
      <pre class="log" ref={box}>
        {shown.map((l) => (
          <div class={cls(l)}>{l}</div>
        ))}
      </pre>
      <DiagDownload peer={peer} base={base} />
    </section>
  )
}

/** DiagDownload: the speaker's diagnostics archive for a bug report (docs/guides/diagnostics.md). */
function DiagDownload({ peer, base }: { peer: Peer; base: string }) {
  const [raw, setRaw] = useState(false)
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState('')
  async function go() {
    setBusy(true)
    setMsg('')
    try {
      const { blob, name } = await api.diag(peer.id, base, raw)
      saveBlob(blob, name)
      setMsg(`${name}, ${Math.round(blob.size / 1024)} KB`)
    } catch (e: any) {
      setMsg(errText(e))
    }
    setBusy(false)
  }
  return (
    <div class="diag">
      <h3>Diagnostics</h3>
      <p class="muted small">
        Everything about this speaker that helps find a problem, in one archive: versions, the system, logs, the config, the network, the
        audio devices, the guards. Passwords, Wi-Fi names, MAC addresses, serials and what was said are blanked out, so it can go with a bug
        report; addresses on your network stay.
      </p>
      <div class="row">
        <button class="primary" disabled={busy} onClick={go}>
          {busy ? 'Collecting… (up to two minutes)' : 'Download diagnostics'}
        </button>
        <label class="inline small">
          <input type="checkbox" checked={raw} onChange={(e) => setRaw(e.currentTarget.checked)} /> keep secrets and names (for yourself only)
        </label>
      </div>
      {msg && <p class="small muted">{msg}</p>}
    </div>
  )
}

/** CalibrationTab: the light sensor against a lux meter (docs/sensor-calibration.md). The speaker
 * measures for ~15 s with its own lights off and stores the point in its config. */
