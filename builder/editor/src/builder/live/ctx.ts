import { createContext, useContext } from 'react'
import type { DynContext } from '../dynamic/types'

/**
 * Live (static snapshot) rendering state. Present only while renderStatic() draws a page for publishing;
 * the editor, previews and thumbnails never provide it, so every live branch is opt-in.
 */
export interface LiveState {
  postId: number
  /** Top-level section being drawn (form actions, dismiss keys). */
  sectionId: string
  /** Absolute action URL of a form section. */
  formAction: (sectionId: string) => string
  /** Container width this pass is drawn for (designs that switch on a JS width check read it). */
  width: number
  /** Breakpoints (px) the section asked about through useNarrow during this pass. */
  bps: Set<number>
  /** Generated CSS (free-form sections' small-screen rules); keyed selectors use data-wb-el. */
  css: string[]
  /** data-el keys to keep in the output as data-wb-el (targets of generated CSS). */
  keepEl: Set<string>
  /** Home URL, no trailing slash (Theme Builder search form action). */
  siteUrl: string
  /** Fixtures / parity only: draw dynamic widgets filled with this sample instead of placeholders. */
  sample?: DynContext
}

export const LiveCtx = createContext<LiveState | null>(null)

/** The live rendering state, or null in the editor. */
export const useLive = () => useContext(LiveCtx)

/** href values a published page may carry (mirrors the server's SafeHref: http(s), mailto, tel, #…, relative). */
export function liveHref(raw?: string): string | undefined {
  const v = (raw ?? '').trim()
  if (!v) return undefined
  const probe = v.replace(/[\u0000- \u007f-\u009f]/g, '')
  if (/^(https?:|mailto:|tel:)/i.test(probe)) return v
  if (/^[a-z][a-z0-9+.-]*:/i.test(probe)) return undefined
  if (probe.startsWith('//') || probe.includes('\\')) return undefined
  return v
}
