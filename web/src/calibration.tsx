import { useEffect, useState } from 'preact/hooks'
import * as api from './api'
import type { Peer } from './api'
import { errText } from './util'

// The Calibration tab: the light sensor against a lux meter or a camera's exposure, the acoustic
// measurement (docs/sensor-calibration.md, docs/acoustic-calibration.md).

/** CalibrationTab: the light sensor against a lux meter (docs/sensor-calibration.md). The speaker
 * measures for ~15 s with its own lights off and stores the point in its config. */
export function CalibrationTab({ peer, base }: { peer: Peer; base: string }) {
  const [cal, setCal] = useState<api.LightCal | null>(null)
  const [lux, setLux] = useState('')
  const [method, setMethod] = useState<'incident' | 'paper'>('incident')
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState('')
  const [err, setErr] = useState('')
  const [confirm, setConfirm] = useState(false)
  const load = () =>
    api.lightCal(peer.id, base).then(
      (c) => setCal(c),
      (e) => setErr(e.status === 404 ? 'This speaker has no light sensor.' : errText(e)),
    )
  useEffect(() => {
    load()
  }, [peer.id])

  async function measure() {
    const v = parseFloat(lux.replace(',', '.'))
    if (!(v > 0)) return setErr('Enter the lux your meter shows.')
    setErr('')
    setMsg('')
    setBusy(true)
    try {
      const c = await api.calibrateLight(peer.id, base, v)
      setCal(c)
      setMsg(
        `Done: the sensor read ${c.measured?.toPrecision(4)} for ${v} lx` +
          (c.before ? ` (it would have said ${Math.round(c.before)} lx before).` : '.'),
      )
    } catch (e: any) {
      setErr(errText(e))
    } finally {
      setBusy(false)
    }
  }

  async function remove() {
    setConfirm(false)
    try {
      setCal(await api.removeLightCal(peer.id, base))
      setMsg('The unit calibration is removed: the board\'s base calibration applies.')
    } catch (e: any) {
      setErr(errText(e))
    }
  }

  return (
    <>
    <section class="card narrow">
      <h3>Light sensor</h3>
      {cal && (
        <p class="small">
          Now: <b>{Math.round(cal.lux * 10) / 10} lx</b> <span class="muted">(reading {cal.reading})</span> ·{' '}
          {cal.source === 'unit' ? (
            <>
              this speaker's calibration <code>{cal.calibration}</code>
            </>
          ) : cal.source === 'board' ? (
            "the model's base calibration (not this unit's)"
          ) : (
            'not calibrated'
          )}
        </p>
      )}
      <div class="row methods">
        <label class="inline small">
          <input type="radio" name="calmethod" checked={method === 'incident'} onChange={() => setMethod('incident')} /> I have an
          incident light meter
        </label>
        <label class="inline small">
          <input type="radio" name="calmethod" checked={method === 'paper'} onChange={() => setMethod('paper')} /> A phone or camera
          and a sheet of white paper
        </label>
      </div>
      {method === 'incident' ? (
        <ol class="small steps">
          <li>In a well-lit room (30 lx or more; white light, not coloured), put the meter in incident mode.</li>
          <li>
            Hold it next to the speaker's top, the dome or diffuser facing up, at the same height — beside the speaker, not on
            it, and without casting your shadow on the speaker.
          </li>
          <li>Enter the lux it shows (or its EV / exposure below) and press Measure. Step back: the speaker measures for about 15 s with its lights off.</li>
          <li>Optional: again in clearly different light (3× brighter or dimmer) — two points also give the curve its slope.</li>
        </ol>
      ) : (
        <ol class="small steps">
          <li>In a well-lit room (white light, not coloured), lay a sheet of plain white matte paper (printer paper, not glossy) flat on the speaker's top.</li>
          <li>
            Meter the sheet with a phone or camera in reflected mode: spot metering on the sheet, the sheet filling the whole
            metered area, no shadow of yours or the phone on it, no glare. A light-meter app shows EV; a camera app in manual
            or pro mode shows the exposure (aperture, shutter, ISO).
          </li>
          <li>Enter it below. Then take the paper off, step back and press Measure: the speaker measures without the sheet, for about 15 s with its lights off.</li>
          <li>Optional: again in clearly different light (3× brighter or dimmer) for the slope.</li>
        </ol>
      )}
      <p class="small muted">
        A phone is no incident meter (its light sensor or its camera aimed at the room are off by several times), but metering
        reflected light off white paper works.
      </p>
      <ExposureToLux key={method} method={method} onLux={setLux} />
      <div class="row">
        <input type="number" aria-label="Lux" min="1" step="any" placeholder="lux" value={lux} onInput={(e) => setLux(e.currentTarget.value)} />
        <button class="primary" disabled={busy} onClick={measure}>
          {busy ? 'Measuring…' : 'Measure'}
        </button>
        {cal?.source === 'unit' &&
          (confirm ? (
            <>
              <span class="small">Remove this speaker's calibration?</span>
              <button onClick={remove}>Remove</button>
              <button onClick={() => setConfirm(false)}>Keep</button>
            </>
          ) : (
            <button class="ghost" onClick={() => setConfirm(true)}>
              Remove calibration
            </button>
          ))}
      </div>
      {msg && <p class="small ok">{msg}</p>}
      {err && <p class="err">{err}</p>}
    </section>
    <AcousticCalCard peer={peer} base={base} />
    </>
  )
}

/** AcousticCalCard: the speaker measuring its own response in the room (Station 3). Opt-in,
 * never automatic: the owner starts an audible ~20 s run of three sweeps; the level picker only
 * goes quieter than the tested -40 dBFS ceiling, and voice/wake come back by themselves afterwards. */
export function AcousticCalCard({ peer, base }: { peer: Peer; base: string }) {
  const [cal, setCal] = useState<api.AcousticCal | null>(null)
  const [level, setLevel] = useState(-40)
  const [confirm, setConfirm] = useState(false)
  const [err, setErr] = useState('')
  const load = () => api.acousticCal(peer.id, base).then(setCal, (e: any) => setErr(errText(e)))
  useEffect(() => {
    load()
  }, [peer.id])
  useEffect(() => {
    if (!cal?.running) return
    const t = setInterval(load, 1000)
    return () => clearInterval(t)
  }, [cal?.running, peer.id])

  async function start() {
    setConfirm(false)
    setErr('')
    try {
      setCal(await api.startAcousticCal(peer.id, base, level))
    } catch (e: any) {
      setErr(errText(e))
    }
  }
  async function cancel() {
    setErr('')
    try {
      setCal(await api.cancelAcousticCal(peer.id, base))
    } catch (e: any) {
      setErr(errText(e))
    }
  }
  if (cal && !cal.supported) return null
  const done = cal && !cal.running && cal.captures?.length ? cal.captures : null
  return (
    <section class="card narrow" id="acoustic">
      <h3>Speaker and room response</h3>
      <p class="small">
        The speaker plays three soft 4-second measurement sweeps and records them itself — about 20 seconds in
        total. You will hear them. The wake word and voice control pause for the run and come back on their own.
      </p>
      <ul class="small steps">
        <li>Stop music, calls and speech before starting — the measurement needs a quiet, still room.</li>
        <li>Stay still and keep others out of the room while it runs.</li>
        <li>The result is a report only: nothing is changed in how the speaker sounds.</li>
      </ul>
      {cal?.running ? (
        <div class="row">
          <button disabled>{cal.stage || 'Measuring…'}</button>
          <button class="ghost" onClick={cancel}>Cancel</button>
        </div>
      ) : confirm ? (
        <div class="row">
          <span class="small">Play three audible sweeps now?</span>
          <button class="primary" onClick={start}>Start calibration</button>
          <button onClick={() => setConfirm(false)}>Not now</button>
        </div>
      ) : (
        <div class="row">
          <label class="inline small">
            Level
            <select value={level} onChange={(e) => setLevel(+e.currentTarget.value)}>
              <option value={-40}>Standard (-40 dBFS)</option>
              <option value={-45}>Quiet (-45 dBFS)</option>
              <option value={-50}>Very quiet (-50 dBFS)</option>
            </select>
          </label>
          <button class="primary" onClick={() => setConfirm(true)}>Start calibration…</button>
        </div>
      )}
      {done && (
        <p class="small">
          {done.some((c) => !c.accepted)
            ? 'Rejected: a capture was invalid — keep the room still and quiet, then try again.'
            : `Accepted: ${done.length} capture${done.length > 1 ? 's' : ''} measured.`}
        </p>
      )}
      {cal && !cal.running && cal.error && <p class="err">{cal.error}</p>}
      {err && <p class="err">{err}</p>}
    </section>
  )
}

// EV (or an exposure) to lux, EV100 = log2(N²/t) − log2(ISO/100) (docs/sensor-calibration.md):
// - incident meter: E = C/100 · 2^EV100, the calibration constant C = 250 (a flat diffuser;
//   ISO 2720 allows 240–400, domes are often 320–340);
// - reflected meter on white paper: the meter reads luminance L = K/100 · 2^EV100 (K = 12.5), and
//   a matte white sheet of reflectance PAPER_R under E lux has L = PAPER_R·E/π, so
//   E = π·L/PAPER_R (≈ 0.46 · 2^EV100: white paper meters ~2.4 stops above the incident EV).
const INCIDENT_C = 250
const REFLECTED_K = 12.5
const PAPER_R = 0.85

function evToLux(ev100: number, method: 'incident' | 'paper'): number {
  return method === 'incident' ? (INCIDENT_C / 100) * Math.pow(2, ev100) : (Math.PI * (REFLECTED_K / 100) * Math.pow(2, ev100)) / PAPER_R
}

/** parseShutter reads "1/60", "1/2", "0.5", "2", "2s" as seconds. */
function parseShutter(s: string): number {
  const v = s.trim().replace(/s$/i, '').replace(',', '.')
  const m = v.match(/^(\d+(?:\.\d+)?)\s*\/\s*(\d+(?:\.\d+)?)$/)
  if (m) return +m[1] / +m[2]
  return v === '' ? NaN : +v
}

const num = (s: string) => (s.trim() === '' ? NaN : +s.trim().replace(',', '.'))

/** ExposureToLux: the meter's EV (or aperture, shutter and ISO) to lux, filled into the lux field
 * as it is typed. */
function ExposureToLux({ method, onLux }: { method: 'incident' | 'paper'; onLux: (s: string) => void }) {
  const [open, setOpen] = useState(method === 'paper') // white paper is always metered as EV or an exposure
  const [mode, setMode] = useState<'ev' | 'exp'>('ev')
  const [ev, setEv] = useState('')
  const [iso, setIso] = useState('100')
  const [f, setF] = useState('')
  const [t, setT] = useState('')

  let ev100 = NaN
  const s = num(iso)
  if (mode === 'ev') ev100 = num(ev) - Math.log2(s / 100)
  else {
    const n = num(f),
      sec = parseShutter(t)
    if (n > 0 && sec > 0) ev100 = Math.log2((n * n) / sec) - Math.log2(s / 100)
  }
  const lux = Number.isFinite(ev100) && s > 0 ? evToLux(ev100, method) : NaN
  useEffect(() => {
    if (open && Number.isFinite(lux)) onLux(String(lux < 100 ? Math.round(lux * 10) / 10 : Math.round(lux)))
  }, [open, lux])

  if (!open)
    return (
      <p class="small">
        <button class="linklike" onClick={() => setOpen(true)}>
          My meter shows EV or an exposure (aperture, shutter, ISO)
        </button>
      </p>
    )
  return (
    <div class="exposure">
      {method === 'incident' ? (
        <p class="small">
          In <b>incident</b> mode (the dome or flat diffuser on, facing up beside the speaker's top), not reflected or spot.
          Computed with the incident constant C = 250; a meter with a dome may be calibrated to about 330, then the true light
          is ~30 % less.
        </p>
      ) : (
        <p class="small">
          The <b>reflected</b> reading off the white sheet (spot, the sheet filling it). Computed for plain white paper
          (reflectance 85 %) and the reflected constant K = 12.5.
        </p>
      )}
      <div class="row">
        <label class="inline small">
          <input type="radio" name="expmode" checked={mode === 'ev'} onChange={() => setMode('ev')} /> EV
        </label>
        <label class="inline small">
          <input type="radio" name="expmode" checked={mode === 'exp'} onChange={() => setMode('exp')} /> aperture and shutter
        </label>
      </div>
      <div class="row">
        {mode === 'ev' ? (
          <label class="field">
            EV <input type="text" inputMode="decimal" value={ev} placeholder="e.g. 7.3" onInput={(e) => setEv(e.currentTarget.value)} />
          </label>
        ) : (
          <>
            <label class="field">
              f/ <input type="text" inputMode="decimal" value={f} placeholder="2.8" onInput={(e) => setF(e.currentTarget.value)} />
            </label>
            <label class="field">
              shutter <input type="text" value={t} placeholder="1/60" onInput={(e) => setT(e.currentTarget.value)} />
            </label>
          </>
        )}
        <label class="field">
          ISO <input type="text" inputMode="numeric" value={iso} onInput={(e) => setIso(e.currentTarget.value)} />
        </label>
        <span class="small muted">
          {Number.isFinite(lux) ? `EV₁₀₀ ${ev100.toFixed(1)} → ${lux < 100 ? lux.toFixed(1) : Math.round(lux)} lx` : 'fill in the fields'}
        </span>
      </div>
    </div>
  )
}
