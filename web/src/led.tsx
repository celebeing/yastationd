import { useEffect, useRef, useState } from 'preact/hooks'
import * as api from './api'
import type { Peer } from './api'
import { draw } from './ledglass'
import type { Frame, TapInfo } from './ledglass'
import { errText } from './util'

// The LED tab: the live preview of the speaker's lights, the playground, the animations.

export function LedTab({ peer, base }: { peer: Peer; base: string }) {
  const cv = useRef<HTMLCanvasElement>(null)
  const [info, setInfo] = useState<TapInfo | null>(null)
  const [err, setErr] = useState('')
  const [fps, setFps] = useState(0)
  const [perceived, setPerceived] = useState(true)
  const pRef = useRef(true)
  pRef.current = perceived

  useEffect(() => {
    let es: EventSource | null = null
    let closed = false
    fetch(api.tapURL(peer.id, base, '/info'))
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error(r.status === 404 ? 'LED preview is off on this speaker (led_preview = true)' : r.statusText))))
      .then((i: TapInfo) => {
        if (closed) return
        setInfo(i)
        es = new EventSource(api.tapURL(peer.id, base, '/frames'))
        let n = 0,
          t0 = performance.now(),
          broken = false // the stream was interrupted: its message goes with the next frame
        es.onmessage = (ev) => {
          if (broken) {
            broken = false
            setErr('')
          }
          draw(cv.current, i, JSON.parse(ev.data), pRef.current)
          n++
          const t = performance.now()
          if (t - t0 > 1000) {
            setFps(Math.round((n * 1000) / (t - t0)))
            n = 0
            t0 = t
          }
        }
        es.onerror = () => {
          broken = true
          setErr('stream interrupted, retrying…')
        }
      })
      .catch((e) => setErr(errText(e)))
    return () => {
      closed = true
      es?.close()
    }
  }, [peer.id])

  return (
    <section class="card">
      <h3>
        LED preview <span class="muted small">{info ? `${fps} fps` : ''}</span>
      </h3>
      {err && <p class="err">{err}</p>}
      <canvas ref={cv} class="led" />
      <label class="inline small">
        <input type="checkbox" checked={perceived} onChange={(e) => setPerceived(e.currentTarget.checked)} /> perceived brightness (undo the LEDs' gamma)
      </label>
      {info && <Playground peer={peer} base={base} info={info} onErr={setErr} />}
      <DDPInfo base={base} />
    </section>
  )
}

/** DDPInfo: what a DDP sender (LedFx) must be told by hand — DDP has no discovery. */
function DDPInfo({ base }: { base: string }) {
  const [d, setD] = useState<api.DDP | null>(null)
  useEffect(() => {
    api.infoFull(base).then((i) => setD(i.ddp || null), () => setD(null))
  }, [base])
  if (!d) return null
  const host = base ? new URL(base).hostname : location.hostname
  return (
    <p class="small muted">
      DDP receiver for LedFx / WLED tools (type DDP, not WLED): <code>{host}</code> port <code>{d.port}</code>,{' '}
      <code>{d.pixels}</code> pixels, {d.order} (RGBW accepted), pixel 0 at the {d.first}. A stream takes the ambilight
      over as sent; 2.5 s after it stops the light is back.
    </p>
  )
}

/** Playground: play any of the speaker's screen animations and expressions, as the old frame-tap
 * viewer did (the tap's /cmd/ endpoint, behind the same login). */
function Playground({ peer, base, info, onErr }: { peer: Peer; base: string; info: TapInfo; onErr: (s: string) => void }) {
  const has = (c: string) => (info.commands || []).includes(c)

  async function cmd(name: string, payload: unknown) {
    onErr('')
    try {
      // the body is the MQTT payload: JSON for most commands, the plain value for a select's
      const body = typeof payload === 'string' ? payload : JSON.stringify(payload)
      const r = await fetch(api.tapURL(peer.id, base, '/cmd/' + name), { method: 'POST', body })
      if (!r.ok) onErr(`${name}: ${(await r.text()) || r.statusText}`)
    } catch (e: any) {
      onErr(`${name}: ${e.message || e}`)
    }
  }

  return (
    <>
      {has('display') && (info.patterns || []).length > 0 && (
        <AnimBrowser
          peer={peer}
          base={base}
          inForce={info.patterns!}
          play={(name, loop) => cmd('display', { surface: 'matrix', op: 'clip', args: { name, loop }, ttl_ms: loop ? 60000 : 0 })}
          clear={() => cmd('display', { surface: 'matrix', op: 'clear' })}
        />
      )}
      {has('ring_animation') && info.ring > 0 && (info.ring_effects || []).length > 0 && (
        <div class="row">
          <span class="k">Ring</span>
          {info.ring_effects!
            .filter((n) => n !== 'none')
            .map((n) => (
              <button onClick={() => cmd('ring_animation', n)}>{n}</button>
            ))}
          <button onClick={() => cmd('ring_animation', 'off')}>Stop</button>
        </div>
      )}
      {has('express') && (info.expressions || []).length > 0 && (
        <div class="row">
          <span class="k">Expression</span>
          {['off', ...info.expressions!.filter((n) => n !== 'off')].map((n) => (
            <button onClick={() => cmd('express', { name: n, ttl_ms: 15000 })}>{n}</button>
          ))}
        </div>
      )}
    </>
  )
}

/** A top folder of the animation browser: the animations in force (the firmware's and the
 * theme's, by the names moments use), or one installed pack's ("@<pack>/<name>" plays it
 * unapplied). */
type AnimRoot = { id: string; title: string; name?: string; prefix: string; names: string[] }

/** The folders (with how many animations each holds) and the animations directly under sub. */
function listing(names: string[], sub: string[]) {
  const pre = sub.length ? sub.join('/') + '/' : ''
  const dirs = new Map<string, number>()
  const files: string[] = []
  for (const n of names) {
    if (!n.startsWith(pre)) continue
    const rest = n.slice(pre.length)
    const i = rest.indexOf('/')
    if (i < 0) files.push(rest)
    else dirs.set(rest.slice(0, i), (dirs.get(rest.slice(0, i)) || 0) + 1)
  }
  return { folders: [...dirs.entries()].sort((a, b) => a[0].localeCompare(b[0])), files: files.sort() }
}

/** AnimBrowser: the animations in columns, as a file browser's column view: the top folders, then
 * each opened folder to the right (the firmware's own are paths like oknix/…, each pack is a top
 * folder); a click on an animation plays it on the speaker. Arrow keys walk the columns. The
 * open path lives in the address after #led/, so the Packs page can link a pack's folder. */
function AnimBrowser(p: { peer: Peer; base: string; inForce: string[]; play: (name: string, loop: boolean) => void; clear: () => void }) {
  const [packs, setPacks] = useState<api.Pack[]>([])
  const [path, setPathState] = useState<string[]>(() => {
    const h = decodeURIComponent(location.hash.slice(1))
    return h.startsWith('led/') ? h.slice(4).split('/').filter(Boolean) : []
  })
  const [filter, setFilter] = useState('')
  const [loop, setLoop] = useState(false)
  const [last, setLast] = useState('')
  const cols = useRef<HTMLDivElement>(null)
  useEffect(() => {
    api.packs(p.peer.id, p.base).then((r) => setPacks(r.packs), () => setPacks([]))
  }, [p.peer.id, p.base])
  useEffect(() => {
    if (cols.current) cols.current.scrollLeft = cols.current.scrollWidth // the newest column in view
  }, [path.join('/'), packs.length])
  const setPath = (s: string[]) => {
    setPathState(s)
    history.replaceState(null, '', '#led' + (s.length ? '/' + s.join('/') : ''))
  }
  const roots: AnimRoot[] = [
    { id: 'in-force', title: 'In force', prefix: '', names: p.inForce },
    ...packs.filter((k) => k.anims?.length).map((k) => ({ id: '@' + k.id, title: k.id === 'custom' ? 'Your own' : k.id, name: k.name, prefix: '@' + k.id + '/', names: k.anims! })),
  ]
  const play = (full: string) => {
    setLast(full)
    p.play(full, loop)
  }
  const q = filter.trim().toLowerCase()
  const root = roots.find((r) => r.id === path[0])
  const sub = root ? path.slice(1) : []
  const found = q ? roots.flatMap((r) => r.names.filter((n) => (r.title + '/' + n).toLowerCase().includes(q)).map((n) => r.prefix + n)) : []
  const total = roots.reduce((n, r) => n + r.names.length, 0)

  // Arrow keys: up and down within a column, right into the open folder, left back out.
  function onKey(e: KeyboardEvent) {
    const b = e.target as HTMLElement
    if (b.tagName !== 'BUTTON') return
    const col = b.closest('.mcol')
    const sib = (el: Element | null | undefined) => el as HTMLElement | null
    let to: HTMLElement | null = null
    if (e.key === 'ArrowDown') to = sib(b.nextElementSibling)
    else if (e.key === 'ArrowUp') to = sib(b.previousElementSibling)
    else if (e.key === 'ArrowRight') to = sib(col?.nextElementSibling?.querySelector('button'))
    else if (e.key === 'ArrowLeft') to = sib(col?.previousElementSibling?.querySelector('button.sel') || col?.previousElementSibling?.querySelector('button'))
    if (!to) return
    e.preventDefault()
    to.focus()
    if (e.key === 'ArrowUp' || e.key === 'ArrowDown') to.click() // a folder opens, an animation plays: as you walk
  }

  const columns: preact.JSX.Element[] = []
  if (!q) {
    columns.push(
      <div class="mcol" role="listbox" aria-label="Folders">
        {roots.map((r) => (
          <button class={'mfolder' + (r.id === path[0] ? ' sel' : '')} onClick={() => setPath([r.id])} title={r.id === 'in-force' ? "The firmware's and the theme's, by the name a moment uses" : `${r.name}: plays without applying the pack`}>
            <span class="grow">{r.title}</span>
            <span class="muted small">{r.names.length}</span>
          </button>
        ))}
      </div>,
    )
    if (root)
      for (let depth = 0; depth <= sub.length; depth++) {
        const at = sub.slice(0, depth)
        const { folders, files } = listing(root.names, at)
        if (!folders.length && !files.length) break
        columns.push(
          <div class="mcol" role="listbox" aria-label={at.length ? at.join('/') : root.title}>
            {folders.map(([d, n]) => (
              <button class={'mfolder' + (sub[depth] === d ? ' sel' : '')} onClick={() => setPath([root.id, ...at, d])}>
                <span class="grow">{d}</span>
                <span class="muted small">{n}</span>
              </button>
            ))}
            {files.map((f) => {
              const full = root.prefix + [...at, f].join('/')
              return (
                <button class={'manim' + (full === last ? ' sel' : '')} onClick={() => play(full)} title={`Play ${full}`}>
                  {f}
                </button>
              )
            })}
          </div>,
        )
      }
  }
  return (
    <div class="animbrowser">
      <div class="row">
        <span class="k">Animation</span>
        <input type="search" aria-label="Find an animation" placeholder={`find among ${total}`} value={filter} onInput={(e) => setFilter(e.currentTarget.value)} />
        <label class="inline small">
          <input type="checkbox" checked={loop} onChange={(e) => setLoop(e.currentTarget.checked)} /> loop
        </label>
        <button onClick={p.clear}>Clear</button>
      </div>
      {q ? (
        <div class="mcols" onKeyDown={onKey}>
          <div class="mcol wide" role="listbox" aria-label="Found">
            {found.slice(0, 300).map((full) => (
              <button class={'manim' + (full === last ? ' sel' : '')} onClick={() => play(full)}>
                {full}
              </button>
            ))}
            {!found.length && <span class="muted small mnote">Nothing matches.</span>}
            {found.length > 300 && <span class="muted small mnote">{found.length - 300} more: narrow the search.</span>}
          </div>
        </div>
      ) : (
        <div class="mcols" ref={cols} onKeyDown={onKey}>
          {columns}
        </div>
      )}
      {last && <p class="small muted">Playing {last}</p>}
    </div>
  )
}
