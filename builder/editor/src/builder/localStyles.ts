/**
 * Local styles: per element, per device × state, raw CSS declarations (Go: internal/webbuilder/local.go).
 *
 * Code sections key them by data-wbc id and publish them with a class per element and @media
 * queries at the design kit's breakpoints (the host's element editor, builder/host/elements/local.ts).
 * Builder sections (every other kind) key them by element key (the key of `els`) and publish them
 * against data-wb-el with @container queries, the way the editor's canvas and the published page
 * both measure width (nativeLocalCSS, patch 0043).
 *
 * localCSS must print byte for byte what Go's LocalCSS / NativeLocalCSS print: the vitest suite runs
 * the shared fixtures of internal/webbuilder/testdata/local, Go runs the render fixture "local".
 *
 * Pure functions, no DOM.
 */
import type { Section } from './types'

export type Device = '' | 'tablet' | 'mobile'
export type State = '' | 'hover' | 'focus' | 'focus-visible' | 'active'

export interface LocalVariant {
  bp: Device
  st: State
  p: Record<string, string>
}

export interface LocalEntry {
  label?: string
  v: LocalVariant[]
}

export type LocalStyles = Record<string, LocalEntry>

export interface Breakpoints {
  tablet: number
  mobile: number
}

export const DEFAULT_BREAKPOINTS: Breakpoints = { tablet: 1023, mobile: 639 }
export const DEVICES: Device[] = ['', 'tablet', 'mobile']
export const STATES: State[] = ['', 'hover', 'focus', 'focus-visible', 'active']

/** Code sections: data-wbc ids (Go: localIDRE). */
export const ID_RE = /^[A-Za-z0-9_-]{1,64}$/
/** Builder sections: element keys ("title", "items.i_x3c7p6o.text"; Go: NativeLocalKeyRE). */
export const NATIVE_KEY_RE = /^[A-Za-z0-9_][A-Za-z0-9_.-]{0,95}$/
const PROP_RE = /^(?:--[A-Za-z0-9_-]{1,80}|-?[a-z][a-z0-9-]{0,62})$/
/** Go's CSSForbiddenTokens (matched after lower-casing and removing whitespace). */
const FORBIDDEN = ['expression(', 'behavior', '-moz-binding', 'javascript:', 'vbscript:', '-o-link', '@import']
const MAX_VALUE = 4096

/** ASCII whitespace trim (Go's localTrim). */
export const trimCss = (s: string) => s.replace(/^[ \t\n\r\f]+|[ \t\n\r\f]+$/g, '')

/** Strings closed, () [] balanced (Go's cssBalanced, without unescaping). */
function balanced(s: string): boolean {
  const stack: string[] = []
  for (let i = 0; i < s.length; i++) {
    const ch = s[i]
    if (ch === '\\') {
      if (i + 1 >= s.length) return false
      i++
    } else if (ch === '"' || ch === "'") {
      let j = i + 1
      while (j < s.length && s[j] !== ch) {
        if (s[j] === '\n') return false
        if (s[j] === '\\') j++
        j++
      }
      if (j >= s.length) return false
      i = j
    } else if (ch === '(' || ch === '[') stack.push(ch)
    else if (ch === ')' || ch === ']') {
      if (stack.pop() !== (ch === ')' ? '(' : '[')) return false
    }
  }
  return stack.length === 0
}

/**
 * Whether name: value is a declaration local styles may hold. The structural rules match Go's
 * LocalDeclOK exactly (name pattern, no ; { } <, no comment, no control characters, balanced);
 * the content rules (forbidden tokens, javascript: URLs) are a subset of Go's sanitizer, which
 * refuses the save when they disagree.
 */
export function declOK(name: string, value: string): boolean {
  if (!PROP_RE.test(name)) return false
  const v = trimCss(value)
  if (!v || v.length > MAX_VALUE || /[<;{}]/.test(v) || v.includes('/*') || v.includes('*/') || v.endsWith('\\')) return false
  for (let i = 0; i < v.length; i++) {
    const c = v.charCodeAt(i)
    if ((c < 0x20 && c !== 9) || c === 0x7f) return false
  }
  if (!balanced(`${name}:${v}`)) return false
  const n = `${name}:${v}`.toLowerCase().replace(/\s+/g, '')
  return !FORBIDDEN.some((f) => n.includes(f))
}

export function bpsOf(b: Breakpoints | null | undefined): Breakpoints {
  const out = { ...DEFAULT_BREAKPOINTS, ...(b ?? {}) }
  if (!(out.tablet >= 768 && out.tablet <= 1439)) out.tablet = DEFAULT_BREAKPOINTS.tablet
  if (!(out.mobile >= 390 && out.mobile <= 767) || out.mobile >= out.tablet) out.mobile = DEFAULT_BREAKPOINTS.mobile
  return out
}

/** Byte order of Go's sort.Strings (UTF-16 code units equal bytes for the ASCII ids and names). */
const byBytes = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0)

export interface CssOptions {
  /**
   * Editor only: show element `id`'s state `st` without the pointer (the panel edits that state):
   * its :st rules apply always (`:not(._wbf)` has the same specificity as the pseudo-class).
   */
  force?: { id: string; st: State } | null
  /** Which ids are printed (default ID_RE: code sections). */
  ids?: RegExp
  /** The device query: @media (code sections, default) or @container (builder sections). */
  at?: 'media' | 'container'
  /**
   * Every declaration !important (builder sections, patch 0044): their renderers set some properties
   * in the element's style attribute (a highlight's color, a heading's size), which no rule beats
   * otherwise. Among local rules the cascade is unchanged (all important: specificity, then order).
   */
  important?: boolean
  /**
   * Editor only: the site's breakpoints on the canvas. The snapshot always holds the default ones,
   * which the server moves to the site's (webbuilder_tokens.go wbBreakpointCSS).
   */
  bps?: Breakpoints
}

const IMPORTANT_RE = /!\s*important$/i

/** The stylesheet of local styles (Go: LocalCSS; with ids NATIVE_KEY_RE and at container, NativeLocalCSS). */
export function localCSS(local: LocalStyles | undefined, bps: Breakpoints | null | undefined, sel: (id: string) => string, opts: CssOptions = {}): string {
  if (!local) return ''
  const re = opts.ids ?? ID_RE
  const ids = Object.keys(local).filter((id) => re.test(id)).sort(byBytes)
  if (!ids.length) return ''
  const b = bpsOf(bps)
  const at = opts.at === 'container' ? '@container' : '@media'
  let out = ''
  for (const bp of DEVICES) {
    const lines: string[] = []
    for (const id of ids) {
      for (const st of STATES) {
        const p: Record<string, string> = {}
        for (const v of local[id]?.v ?? []) if (v.bp === bp && v.st === st) Object.assign(p, v.p)
        const keys = Object.keys(p).filter((k) => declOK(k, p[k])).sort(byBytes)
        if (!keys.length) continue
        let s = sel(id) + ':not(#_):not(#_)'
        if (st) s += opts.force && opts.force.id === id && opts.force.st === st ? ':not(._wbf)' : ':' + st
        lines.push(s + '{' + keys.map((k) => k + ':' + withImportant(trimCss(p[k]), opts.important)).join(';') + '}')
      }
    }
    if (!lines.length) continue
    if (!bp) out += lines.join('\n') + '\n'
    else out += `${at} (max-width:${bp === 'mobile' ? b.mobile : b.tablet}px){\n${lines.join('\n')}\n}\n`
  }
  return out
}

const withImportant = (v: string, on: boolean | undefined) => (on && !IMPORTANT_RE.test(v) ? v + ' !important' : v)

/** A builder section's element selector: data-el in the editor, data-wb-el on the published page. */
export const elSel = (sectionId: string, attr: 'data-el' | 'data-wb-el') => (key: string) => `[${attr}="${`${sectionId}:${key}`.replace(/["\\]/g, '\\$&')}"]`

/**
 * A builder section's local styles (Go: NativeLocalCSS): element keys, default breakpoints,
 * @container queries. Code sections print nothing here (their host does).
 */
export function nativeLocalCSS(s: Pick<Section, 'id' | 'kind' | 'local'>, attr: 'data-el' | 'data-wb-el', opts: Pick<CssOptions, 'force' | 'bps'> = {}): string {
  if (s.kind === 'code' || !s.local) return ''
  return localCSS(s.local, opts.bps, elSel(s.id, attr), { ...opts, ids: NATIVE_KEY_RE, at: 'container', important: true })
}

/** The element keys of a builder section that nativeLocalCSS prints a rule for. */
export function nativeLocalKeys(s: Pick<Section, 'kind' | 'local'>): string[] {
  if (s.kind === 'code' || !s.local) return []
  return Object.entries(s.local)
    .filter(([k, e]) => NATIVE_KEY_RE.test(k) && (e?.v ?? []).some((v) => DEVICES.includes(v.bp) && STATES.includes(v.st) && Object.entries(v.p ?? {}).some(([n, val]) => declOK(n, val))))
    .map(([k]) => k)
}

/* ---------- Reading and writing (the editor's panels; the host's element editor re-exports these) ---------- */

/** Declarations of one variant (merged when the list repeats it). */
export function variantOf(local: LocalStyles | undefined, id: string, bp: Device, st: State): Record<string, string> {
  const p: Record<string, string> = {}
  for (const v of local?.[id]?.v ?? []) if (v.bp === bp && v.st === st) Object.assign(p, v.p)
  return p
}

/** The devices a device inherits from, nearest first (desktop first: mobile ← tablet ← desktop). */
export const deviceChain = (bp: Device): Device[] => (bp === 'mobile' ? ['mobile', 'tablet', ''] : bp === 'tablet' ? ['tablet', ''] : [''])

/**
 * The local value that applies to prop at device bp and state st, and where it is set: the
 * state's own variants (nearest device first), then the normal state's.
 */
export function localValue(local: LocalStyles | undefined, id: string, bp: Device, st: State, prop: string): { value: string; bp: Device; st: State } | null {
  const states: State[] = st ? [st, ''] : ['']
  for (const s of states) {
    for (const d of deviceChain(bp)) {
      const v = variantOf(local, id, d, s)[prop]
      if (v !== undefined && trimCss(v) !== '') return { value: v, bp: d, st: s }
    }
  }
  return null
}

/** Sets (value) or removes (null / '') declarations of one variant; returns the new styles (pruned). */
export function setDecls(local: LocalStyles | undefined, id: string, bp: Device, st: State, decls: Record<string, string | null>): LocalStyles {
  const next: LocalStyles = { ...(local ?? {}) }
  const entry: LocalEntry = next[id] ? { ...next[id], v: [...next[id].v] } : { v: [] }
  const merged = variantOf(local, id, bp, st)
  for (const [k, v] of Object.entries(decls)) {
    if (v === null || trimCss(v) === '') delete merged[k]
    else merged[k] = v
  }
  const others = entry.v.filter((v) => !(v.bp === bp && v.st === st))
  entry.v = Object.keys(merged).length ? [...others, { bp, st, p: merged }] : others
  // Canonical order: device, then state (stable JSON, the same edits give the same doc).
  entry.v.sort((a, b) => DEVICES.indexOf(a.bp) - DEVICES.indexOf(b.bp) || STATES.indexOf(a.st) - STATES.indexOf(b.st))
  if (entry.v.length) next[id] = entry
  else delete next[id]
  return next
}

/** Which device × state variants of the element hold declarations ("device|state"). */
export function overrides(local: LocalStyles | undefined, id: string): Set<string> {
  const out = new Set<string>()
  for (const v of local?.[id]?.v ?? []) if (Object.keys(v.p).length) out.add(`${v.bp}|${v.st}`)
  return out
}

/** The element's whole local style (copy style), or null. */
export const entryOf = (local: LocalStyles | undefined, id: string): LocalEntry | null => (local?.[id]?.v.length ? JSON.parse(JSON.stringify(local[id])) : null)

/**
 * Keys of `keyed` (els or local) that name an item ("items.<id>.<rest>") copied onto the item's new id
 * (map: old id → new id). `keep` keeps the old keys too (a copy inside the same section).
 */
export function remapItemKeys<T>(keyed: Record<string, T> | undefined, map: Map<string, string>, keep: boolean, clone: (v: T) => T): Record<string, T> {
  const out: Record<string, T> = {}
  for (const [k, v] of Object.entries(keyed ?? {})) {
    const p = k.split('.')
    const moved = p[0] === 'items' && map.has(p[1])
    if (!moved || keep) out[k] = clone(v)
    if (moved) out[`items.${map.get(p[1])}.${p.slice(2).join('.')}`] = clone(v)
  }
  return out
}

/** A deep copy of local styles (plain JSON). */
export const cloneLocal = (e: LocalEntry): LocalEntry => JSON.parse(JSON.stringify(e)) as LocalEntry

/** `local` (or `cls`) without the keys of items in `gone`; undefined when nothing is left. */
export function dropItemKeys<T>(local: Record<string, T> | undefined, gone: Set<string>): Record<string, T> | undefined {
  if (!local) return local
  const out = Object.fromEntries(Object.entries(local).filter(([k]) => !(k.startsWith('items.') && gone.has(k.split('.')[1]))))
  return Object.keys(out).length ? out : undefined
}

/* ---------- Global classes (patch 0049; Go: classes.go) ---------- */

/** A class id (Go: ClassIDRE). */
export const CLASS_ID_RE = /^c_[a-z0-9]{4,24}$/
export const MAX_CLASSES_PER_ELEMENT = 8

/** A class's published selector (Go: ClassSelector). */
export const classSel = (id: string) => `[data-wb-cls~="${id}"]`

/** The site's stylesheet of every class (Go: ClassesCSS); printed by the server, not the snapshot. */
export function classesCSS(classes: LocalStyles | undefined): string {
  return localCSS(classes, null, classSel, { ids: CLASS_ID_RE, at: 'container', important: true })
}

/** An element's class ids as published: valid, unique, in byte order (renderStatic's data-wb-cls). */
export function clsIds(ids: string[] | undefined): string[] {
  return [...new Set((ids ?? []).filter((id) => CLASS_ID_RE.test(id)))].sort(byBytes)
}

/**
 * The editor canvas's rules of a section's classes, against data-el: per element, the variants of
 * its classes in id order (the order the server's stylesheet prints them, so the later id wins
 * there too). Printed before the section's own local styles, which win over a class's value.
 */
export function sectionClassCSS(s: Pick<Section, 'id' | 'kind' | 'cls'>, classes: LocalStyles | undefined, attr: 'data-el' | 'data-wb-el', opts: Pick<CssOptions, 'force' | 'bps'> = {}): string {
  if (s.kind === 'code' || !s.cls || !classes) return ''
  const merged: LocalStyles = {}
  for (const [k, ids] of Object.entries(s.cls)) {
    if (!NATIVE_KEY_RE.test(k)) continue
    const v = clsIds(ids).flatMap((id) => classes[id]?.v ?? [])
    if (v.length) merged[k] = { v }
  }
  return localCSS(merged, opts.bps, elSel(s.id, attr), { ...opts, ids: NATIVE_KEY_RE, at: 'container', important: true })
}

/** A new class id not in `taken`. */
export function newClassId(taken: LocalStyles | undefined): string {
  for (;;) {
    const id = 'c_' + Math.random().toString(36).slice(2, 10).padEnd(6, '0')
    if (CLASS_ID_RE.test(id) && !taken?.[id]) return id
  }
}
