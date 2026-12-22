import { useSyncExternalStore } from 'react'
import { DEFAULT_BREAKPOINTS, type Breakpoints } from './localStyles'

/**
 * Host seam of the site's design tokens (Pursae Web Builder): CSS variables (--wb-<name>) that
 * colour, length and shadow fields offer, the CSS that defines them on the canvas (the published
 * page gets it from the server) and the site's breakpoints of device styles. Absent in the
 * standalone builder: fields offer no variables and the breakpoints are the defaults.
 */
export interface TokenVar {
  /** color, font, text, space, size, radius, shadow */
  group: string
  name: string
  value: string
}

export interface DesignTokensView {
  css: string
  vars: TokenVar[]
  breakpoints: Breakpoints
}

const NONE: DesignTokensView = { css: '', vars: [], breakpoints: DEFAULT_BREAKPOINTS }
let view = NONE
const subs = new Set<() => void>()

export function setDesignTokens(next: DesignTokensView | null | undefined) {
  view = next ?? NONE
  if (typeof document !== 'undefined') {
    let el = document.getElementById('wb-canvas-tokens')
    if (!el && view.css) {
      el = document.createElement('style')
      el.id = 'wb-canvas-tokens'
      document.head.appendChild(el)
    }
    if (el) el.textContent = view.css
  }
  subs.forEach((f) => f())
}

export const getDesignTokens = () => view

const subscribe = (f: () => void) => {
  subs.add(f)
  return () => {
    subs.delete(f)
  }
}
export const useDesignTokens = () => useSyncExternalStore(subscribe, () => view, () => NONE)

/** The CSS value of a variable. */
export const tokenRef = (v: Pick<TokenVar, 'name'>) => `var(--wb-${v.name})`

/** `c` when it reads a colour token, for fields that otherwise turn a colour into #rrggbb. */
export const colorRef = (c: string | undefined): string | undefined => (c && /^var\(--wb-color-[a-z0-9-]+\)$/.test(c) ? c : undefined)

/** The #rrggbb of a colour or of the token it reads, for the browser's colour picker. */
export function pickerHex(value: string, vars: TokenVar[]): string {
  const raw = vars.find((v) => tokenRef(v) === value)?.value ?? value
  if (/^#[0-9a-f]{6}$/i.test(raw)) return raw
  if (/^#[0-9a-f]{3}$/i.test(raw)) return '#' + raw.slice(1).replace(/./g, (x) => x + x)
  return '#000000'
}

const GROUP_OF: [RegExp, string[]][] = [
  [/radius/, ['radius']],
  [/shadow/, ['shadow']],
  [/^font-size$/, ['text']],
  [/^font-family$/, ['font']],
  [/(^|-)(width|height|flex-basis)$/, ['size', 'space']],
  [/^(padding|margin|gap|row-gap|column-gap|top|right|bottom|left|inset)/, ['space']],
  [/color|^background$|^fill$|^stroke$/, ['color']],
]

/** The variables that fit a CSS property. */
export function tokensFor(prop: string, vars: TokenVar[]): TokenVar[] {
  const groups = GROUP_OF.find(([re]) => re.test(prop))?.[1] ?? []
  return vars.filter((v) => groups.includes(v.group))
}
