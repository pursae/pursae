/**
 * The Style tab per device. An element's settings (Section.els, ElStyle) are what the desktop shows; in the
 * tablet and phone view a change is written to the element's local styles of that device (Section.local),
 * and the controls show what the device shows: its own value, else the wider device's, else the desktop's.
 *
 * Pure functions, no DOM (useDeviceEl is the hook around them).
 */
import { cardCss, elCss } from './data'
import { localValue, setDecls, trimCss, variantOf, type Device, type LocalStyles } from './localStyles'
import type { Box4, ElKind, ElStyle, Section } from './types'

/**
 * Settings that are CSS on the element itself, so a device can have its own. The rest has one value: the
 * font family (the page loads the fonts its settings name), motion, icon colors, image fit …
 */
const DEVICE_KEYS = new Set<keyof ElStyle>([
  'margin', 'mt', 'mb', 'ml', 'mr', 'padding', 'fontSize', 'fontWeight', 'lineHeight', 'letterSpacing', 'color', 'bg', 'radius', 'align',
  'width', 'widthUnit', 'maxWidth', 'maxWidthUnit', 'height', 'heightUnit', 'border', 'shadow', 'transform', 'italic',
])

export type StyleKind = ElKind | 'card'

/** Whether a setting can differ per device on this kind of element (an image's corners are on the picture inside it). */
export const deviceKey = (k: keyof ElStyle, kind: StyleKind) => kind !== 'icon' && DEVICE_KEYS.has(k) && !(kind === 'image' && k === 'radius')

const kebab = (k: string) => k.replace(/[A-Z]/g, (c) => '-' + c.toLowerCase())

/** The declarations an ElStyle gives the element (elCss / cardCss with CSS names). */
function decls(es: ElStyle, kind: StyleKind): Record<string, string> {
  const css = (kind === 'card' ? cardCss(es) : elCss(es, kind)) as Record<string, string | number | undefined>
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(css)) if (v !== undefined) out[kebab(k)] = typeof v === 'number' && k === 'borderRadius' ? `${v}px` : String(v)
  return out
}

/** The large size a phone cannot hold, shrinking with the page's width as section titles do; null when it fits. */
export function fluidSize(px: number | undefined): string | null {
  if (!px || px <= 32) return null
  return `clamp(30px, ${(px / 12).toFixed(2)}cqi, ${px}px)`
}
const FLUID = /^clamp\(30px, ([\d.]+)cqi, ([\d.]+)px\)$/
export const isFluid = (v: string | undefined) => !!v && FLUID.test(trimCss(v))

/** The width each device view draws the page at (view.ts DEVICE_W), for the size a fluid value has there. */
const VIEW_W: Record<Device, number> = { '': 1280, tablet: 820, mobile: 400 }

const num = (v: string, unit: string): number | undefined => {
  const m = new RegExp(`^(-?\\d*\\.?\\d+)${unit}$`).exec(v)
  return m ? Number(m[1]) : undefined
}
const len = (v: string, units: string): [number, string] | undefined => {
  const m = new RegExp(`^(-?\\d*\\.?\\d+)(${units})$`).exec(v)
  return m ? [Number(m[1]), m[2]] : undefined
}
const box = (v: string): Box4 | undefined => {
  const p = v.split(/\s+/).map((x) => (x === '0' ? 0 : num(x, 'px')))
  if (!p.length || p.length > 4 || p.some((x) => x === undefined)) return undefined
  const [t, r = t, b = t, l = r] = p as number[]
  return { t, r, b, l }
}

/** A declaration as the setting it came from; undefined for a value the controls cannot show. */
function read(prop: string, raw: string, bp: Device, kind: StyleKind): Partial<ElStyle> | undefined {
  const v = trimCss(raw).replace(/\s*!important$/i, '')
  const one = <K extends keyof ElStyle>(k: K, x: ElStyle[K] | undefined): Partial<ElStyle> | undefined => (x === undefined ? undefined : ({ [k]: x } as Partial<ElStyle>))
  switch (prop) {
    case 'font-size': {
      const m = FLUID.exec(v)
      if (m) return { fontSize: Math.round(Math.min(Number(m[2]), Math.max(30, (Number(m[1]) * VIEW_W[bp]) / 100))) }
      return one('fontSize', num(v, 'px'))
    }
    case 'font-weight':
      return one('fontWeight', num(v, ''))
    case 'line-height':
      return one('lineHeight', num(v, ''))
    case 'letter-spacing':
      return one('letterSpacing', num(v, 'em'))
    case 'color':
      return { color: v }
    case 'background':
    case 'background-color':
      return { bg: v }
    case 'border-radius':
      return one('radius', num(v, 'px'))
    case 'text-align':
      return v === 'left' || v === 'center' || v === 'right' ? { align: v } : undefined
    case 'text-transform':
      return v === 'none' || v === 'uppercase' || v === 'lowercase' || v === 'capitalize' ? { transform: v } : undefined
    case 'font-style':
      return v === 'italic' ? { italic: true } : v === 'normal' ? { italic: false } : undefined
    case 'border':
      return { border: v }
    case 'box-shadow':
      return { shadow: v }
    case 'padding':
      return one('padding', box(v))
    case 'margin': {
      const m = box(v)
      return m && { margin: m, mt: undefined, mr: undefined, mb: undefined, ml: undefined }
    }
    case 'margin-top':
      return one('mt', num(v, 'px'))
    case 'margin-right':
      return one('mr', num(v, 'px'))
    case 'margin-bottom':
      return one('mb', num(v, 'px'))
    case 'margin-left':
      return one('ml', num(v, 'px'))
    case 'width': {
      if (v === 'auto') return { width: undefined, widthUnit: undefined }
      const x = len(v, 'px|%|vw')
      return x && { width: x[0], widthUnit: x[1] as ElStyle['widthUnit'] }
    }
    case 'max-width': {
      const x = len(v, 'px|%')
      return x && { maxWidth: x[0], maxWidthUnit: x[1] as ElStyle['maxWidthUnit'] }
    }
    case 'height':
    case 'min-height': {
      if ((prop === 'min-height') !== (kind === 'heading' || kind === 'text' || kind === 'link' || kind === 'card')) return undefined
      if (v === 'auto') return { height: undefined, heightUnit: undefined }
      const x = len(v, 'px|vh')
      return x && { height: x[0], heightUnit: x[1] as ElStyle['heightUnit'] }
    }
  }
  return undefined
}

/** `margin` before `margin-top`, as the stylesheet prints them. */
const PROPS = [
  'font-size', 'font-weight', 'line-height', 'letter-spacing', 'color', 'background', 'background-color', 'border-radius', 'text-align', 'text-transform', 'font-style',
  'border', 'box-shadow', 'padding', 'margin', 'margin-top', 'margin-right', 'margin-bottom', 'margin-left', 'width', 'max-width', 'height', 'min-height',
]

/** The element's settings as the device shows them. The desktop view: its settings as they are. */
export function esAt(s: Pick<Section, 'els' | 'local'>, el: string, bp: Device, kind: StyleKind): ElStyle {
  const es: ElStyle = s.els?.[el] ?? {}
  if (!bp) return es
  let out: ElStyle = { ...es }
  // Free-form nodes have sizes for phones of their own (patch 0017).
  if (bp === 'mobile' && es.m) out = { ...out, ...(es.m.fontSize !== undefined && { fontSize: es.m.fontSize }), ...(es.m.lineHeight !== undefined && { lineHeight: es.m.lineHeight }), ...(es.m.padding && { padding: es.m.padding }) }
  for (const p of PROPS) {
    const v = localValue(s.local, el, bp, '', p)
    // `max-width: 100%` comes with a width; it is not a choice of its own.
    if (!v || (p === 'max-width' && trimCss(v.value) === '100%' && localValue(s.local, el, bp, '', 'width'))) continue
    const x = read(p, v.value, bp, kind)
    if (x && Object.keys(x).every((k) => deviceKey(k as keyof ElStyle, kind))) Object.assign(out, x)
  }
  return out
}

/** Which settings the device has a value of its own for. */
export function ownKeys(local: LocalStyles | undefined, el: string, bp: Device, kind: StyleKind): Set<keyof ElStyle> {
  const out = new Set<keyof ElStyle>()
  if (!bp) return out
  for (const [p, v] of Object.entries(variantOf(local, el, bp, ''))) {
    if (isFluid(v)) continue // set with the desktop's size, not by hand
    for (const k of Object.keys(read(p, v, bp, kind) ?? {})) if (deviceKey(k as keyof ElStyle, kind)) out.add(k as keyof ElStyle)
  }
  return out
}

/** The declarations of a device's own values for `keys` (all of them when left out), as removals. */
export function clearOwn(local: LocalStyles | undefined, el: string, bp: Device, kind: StyleKind, keys?: (keyof ElStyle)[]): Record<string, null> {
  const out: Record<string, null> = {}
  for (const [p, v] of Object.entries(variantOf(local, el, bp, ''))) {
    const read1 = Object.keys(read(p, v, bp, kind) ?? {}) as (keyof ElStyle)[]
    if (read1.some((k) => deviceKey(k, kind) && (!keys || keys.includes(k)))) out[p] = null
    // The `max-width: 100%` a width brings goes with it.
    if (p === 'max-width' && trimCss(v) === '100%' && keys?.includes('width')) out[p] = null
  }
  return out
}

/** The device's own declarations the Style tab shows (to copy them to another element). */
export function pickOwn(local: LocalStyles | undefined, el: string, bp: Device, kind: StyleKind): Record<string, string> {
  const v = variantOf(local, el, bp, '')
  return Object.fromEntries(Object.keys(clearOwn(local, el, bp, kind)).map((p) => [p, v[p]]))
}

const WIDER: Record<Device, Device> = { mobile: 'tablet', tablet: '', '': '' }

export interface DeviceChange {
  /** For the settings that have one value on every device (Section.els). */
  patch: Partial<ElStyle>
  /** For the device's local style. */
  at: Device
  decls: Record<string, string | null>
}

/**
 * A change made in the device's view. Tablet and phone: the declarations that differ from what the device
 * shows now go to its local style, a cleared setting removes its declaration. Desktop: the settings, and
 * with a large font size the fluid size narrower screens get, unless they have a size of their own.
 */
export function deviceChange(s: Pick<Section, 'els' | 'local'>, el: string, bp: Device, kind: StyleKind, patch: Partial<ElStyle>): DeviceChange {
  if (!bp) {
    const out: DeviceChange = { patch, at: 'tablet', decls: {} }
    if (!('fontSize' in patch) || kind === 'card' || kind === 'icon' || kind === 'image') return out
    const cur = variantOf(s.local, el, 'tablet', '')['font-size']
    if ((cur === undefined || isFluid(cur)) && s.els?.[el]?.m?.fontSize === undefined) {
      const next = fluidSize(patch.fontSize)
      if (next !== (cur ?? null)) out.decls['font-size'] = next
    }
    return out
  }
  const keys = Object.keys(patch) as (keyof ElStyle)[]
  // A new font family changes every device, with the weight it needs.
  if (keys.includes('font')) return { patch, at: bp, decls: {} }
  const own = Object.fromEntries(keys.filter((k) => deviceKey(k, kind)).map((k) => [k, patch[k]])) as Partial<ElStyle>
  const rest = Object.fromEntries(keys.filter((k) => !deviceKey(k, kind)).map((k) => [k, patch[k]])) as Partial<ElStyle>
  const cur = esAt(s, el, bp, kind)
  const before = decls(cur, kind)
  const after = decls({ ...cur, ...own }, kind)
  const out: Record<string, string | null> = {}
  for (const p of new Set([...Object.keys(before), ...Object.keys(after)])) if (after[p] !== before[p]) out[p] = after[p] ?? null
  // "Auto" where the wider screens have a size: said, not left out.
  const wider = decls(esAt(s, el, WIDER[bp], kind), kind)
  for (const p of ['width', 'height', 'min-height']) if (out[p] === null && wider[p] !== undefined) out[p] = 'auto'
  // The same value again (a slider let go where it was) still makes it the device's own.
  for (const [p, v] of Object.entries(decls(own as ElStyle, kind))) if (!(p in out) && after[p] === v) out[p] = v
  return { patch: rest, at: bp, decls: out }
}

/** The local styles after a change (the reducer's part of an elStyle action). */
export function applyDecls(local: LocalStyles | undefined, el: string, bp: Device, d: Record<string, string | null>): LocalStyles | undefined {
  if (!Object.keys(d).length) return local
  const next = setDecls(local, el, bp, '', d)
  return Object.keys(next).length ? next : undefined
}

