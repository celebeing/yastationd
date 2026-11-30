import { frontSize, LIN, LUT, paintFront, rgbCss, unhex } from './ledframe'
import type { FrontFrame, FrontInfo } from './ledframe'

// The LED preview's picture (docs/led-preview.md): the speaker's lights drawn on a canvas as they
// look behind its fabric.

export type TapInfo = FrontInfo & {
  name: string
  board: string
  ring: number
  outer?: number
  ambilight: number
  expressions?: string[]
  ring_effects?: string[] | null
  patterns?: string[]
  commands?: string[]
}
export type Frame = FrontFrame & { seq: number; ring?: string; outer?: string; ambilight?: string }

// The glass: room around the front display for its glow, a reused canvas for it, and the fabric's
// weave as a tile (a fine square weave turned 45° on Station 3, diagonal stripes on the minis).
const GLASS_PAD = 24
let front: HTMLCanvasElement | null = null
function frontCanvas(w: number, h: number) {
  front ??= document.createElement('canvas')
  if (front.width !== Math.ceil(w) || front.height !== Math.ceil(h)) {
    front.width = Math.ceil(w)
    front.height = Math.ceil(h)
  }
  return front
}
const tiles: Record<string, HTMLCanvasElement> = {}
function weaveTile(kind: 'grid' | 'stripes') {
  if (tiles[kind]) return tiles[kind]
  const n = 8,
    period = 4
  const t = document.createElement('canvas')
  t.width = t.height = n
  const c = t.getContext('2d')!
  const img = c.createImageData(n, n)
  for (let y = 0; y < n; y++)
    for (let x = 0; x < n; x++) {
      const a = 0.5 + 0.5 * Math.cos((2 * Math.PI * (x + y)) / period),
        b = 0.5 + 0.5 * Math.cos((2 * Math.PI * (x - y)) / period)
      const hole = kind === 'stripes' ? (1 - a) ** 2 : ((1 - a) * (1 - b)) ** 0.7
      const v = Math.round(255 * (1 - 0.5 * hole)),
        o = (y * n + x) * 4
      img.data[o] = img.data[o + 1] = img.data[o + 2] = v
      img.data[o + 3] = 255
    }
  c.putImageData(img, 0, 0)
  return (tiles[kind] = t)
}

/** drawRing draws a ring as the board's LEDs look: a belt round the body, blended from pixel to
 * pixel — a circle for the Mini 3 Pro's outer ring (kind 'outer'), a square on the box-shaped orion
 * (Station 3, drawn bigger) — or a small disc of sectors (the Minis' ring, bergamot's and the Mini 3
 * Pro's inner one: a pie, half the size); others as dots. Index 0 at the top, clockwise, as on the
 * units. col(k) is pixel k's shown RGB. */
function drawRing(ctx: CanvasRenderingContext2D, board: string, n: number, col: (k: number) => number[], cx: number, cy: number, rr: number, dotR: number) {
  const ang = (k: number) => -Math.PI / 2 + (2 * Math.PI * k) / n
  const css = (c: number[]) => rgbCss(c[0], c[1], c[2])
  const half = Math.PI / n
  const belt = (radius: number, square: boolean, width: number) => {
    const M = 360
    const at = (t: number) => {
      const c = Math.cos(t),
        s = Math.sin(t),
        m = square ? Math.max(Math.abs(c), Math.abs(s)) : 1
      return [cx + (radius * c) / m, cy + (radius * s) / m]
    }
    ctx.lineWidth = width
    ctx.lineCap = 'square'
    for (let j = 0; j < M; j++) {
      const t0 = -Math.PI / 2 + (2 * Math.PI * j) / M
      const u = (j / M) * n,
        k = Math.floor(u) % n,
        fr = u - Math.floor(u)
      const a = col(k),
        b = col((k + 1) % n)
      ctx.strokeStyle = css(a.map((v, q) => Math.round(v + (b[q] - v) * fr)))
      const [x0, y0] = at(t0),
        [x1, y1] = at(t0 + (2 * Math.PI) / M)
      ctx.beginPath()
      ctx.moveTo(x0, y0)
      ctx.lineTo(x1, y1)
      ctx.stroke()
    }
  }
  if (board === 'outer') belt(rr, false, dotR * 0.9)
  else if (board === 'orion') belt(rr * 0.9, true, dotR * 1.4)
  else if (board === 'bergamot' || board === 'pickle') {
    const r = rr / 2
    for (let k = 0; k < n; k++) {
      ctx.fillStyle = css(col(k))
      ctx.beginPath()
      ctx.moveTo(cx, cy)
      ctx.arc(cx, cy, r, ang(k) - half + 0.05, ang(k) + half - 0.05)
      ctx.closePath()
      ctx.fill()
    }
  } else {
    for (let k = 0; k < n; k++) {
      ctx.fillStyle = css(col(k))
      ctx.beginPath()
      ctx.arc(cx + rr * Math.cos(ang(k)), cy + rr * Math.sin(ang(k)), dotR, 0, 2 * Math.PI)
      ctx.fill()
    }
  }
}

export function draw(c: HTMLCanvasElement | null, i: TapInfo, f: Frame, perceived: boolean) {
  if (!c) return
  const ctx = c.getContext('2d')!
  const lut = perceived ? LUT : LIN
  const show = (v: number) => lut[v]
  const P = 16
  const S7 = 1.3 // px per seg7 unit (a digit is 100 high)
  const [sw, sh] = frontSize(i, P, S7)
  const rr = Math.max(60, sh / 2)
  const rx = (sw ? 20 + sw + 36 : 20) + rr
  const height = Math.max(sh, 2 * rr) + 40
  const ry = height / 2
  const ax = rx + rr + 40
  const width = i.ambilight ? ax + 30 : rx + rr + 20
  if (c.width !== width || c.height !== height) {
    c.width = width
    c.height = height
  }
  ctx.fillStyle = '#000'
  ctx.fillRect(0, 0, width, height)
  const dot = (x: number, y: number, r: number, R: number, G: number, B: number) => {
    ctx.fillStyle = rgbCss(R, G, B)
    ctx.beginPath()
    ctx.arc(x, y, r, 0, 2 * Math.PI)
    ctx.fill()
  }
  // The front display is drawn on its own canvas, then put on the glass: its light diffused (a soft
  // edge and a wide glow) and seen through the fabric's weave, as in cmd/demoreel.
  const fx = 20,
    fy = (height - sh) / 2
  const fc = frontCanvas(sw + 2 * GLASS_PAD, sh + 2 * GLASS_PAD)
  const fctx = fc.getContext('2d')!
  fctx.fillStyle = '#000'
  fctx.fillRect(0, 0, fc.width, fc.height)
  let edge = 0,
    halo = 0,
    weave: 'grid' | 'stripes' = 'grid'
  if (paintFront(fctx, i, f, lut, GLASS_PAD, GLASS_PAD, P, S7)) {
    if (f.seg7 && i.seg7) [edge, halo, weave] = [S7 * 1.2, S7 * 9, 'stripes']
    else [edge, halo] = [P * 0.12, P * 0.7] // Station 3's screen LEDs are square and touch: cells, not dots
  }
  if (sw) {
    const gx = fx - GLASS_PAD,
      gy = fy - GLASS_PAD
    ctx.save()
    ctx.filter = `blur(${edge}px)`
    ctx.drawImage(fc, gx, gy)
    ctx.globalCompositeOperation = 'lighter'
    ctx.globalAlpha = 0.3
    ctx.filter = `blur(${halo}px)`
    ctx.drawImage(fc, gx, gy)
    ctx.globalAlpha = 1
    ctx.filter = 'none'
    ctx.globalCompositeOperation = 'multiply'
    ctx.fillStyle = ctx.createPattern(weaveTile(weave), 'repeat')!
    ctx.fillRect(gx, gy, fc.width, fc.height)
    ctx.restore()
  }
  if (f.outer && i.outer) {
    const px = unhex(f.outer)
    const col = (k: number) => [show(px[k * 3]), show(px[k * 3 + 1]), show(px[k * 3 + 2])]
    drawRing(ctx, 'outer', i.outer, col, rx, ry, rr, Math.min(8, ((rr * Math.PI) / i.outer) * 0.7))
  }
  if (f.ring && i.ring) {
    const px = unhex(f.ring)
    const col = (k: number) => [show(px[k * 3]), show(px[k * 3 + 1]), show(px[k * 3 + 2])]
    drawRing(ctx, i.board, i.ring, col, rx, ry, rr, Math.min(8, ((rr * Math.PI) / i.ring) * 0.7))
  }
  if (f.ambilight && i.ambilight) {
    const px = unhex(f.ambilight),
      step = (height - 40) / i.ambilight
    for (let k = 0; k < i.ambilight; k++) {
      const W = px[k * 4 + 3]
      const mix = (v: number) => Math.min(255, show(Math.min(255, v + W)))
      dot(ax, 20 + step * (k + 0.5), Math.min(9, step * 0.4), mix(px[k * 4]), mix(px[k * 4 + 1]), mix(px[k * 4 + 2]))
    }
  }
}

/** LogTab: the tail of the daemon's log or the system log (kernel, Wi-Fi driver…), refreshed while
 * following; a filter keeps the matching lines (docs/web-ui.md). */
