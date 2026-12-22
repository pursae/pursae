/**
 * A builder section's local styles on the editor canvas (patch 0044; localStyles.ts nativeLocalCSS
 * against data-el). The state the Device and state styles panel edits shows without the pointer.
 */
import { useSyncExternalStore } from 'react'
import { nativeLocalCSS, sectionClassCSS, type State } from './localStyles'
import { docClasses } from './host'
import { useB } from './store'
import { useDesignTokens } from './designTokens'
import type { Section } from './types'

type Forced = { sectionId: string; el: string; st: State } | null
let forced: Forced = null
const listeners = new Set<() => void>()
const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => {
    listeners.delete(l)
  }
}

/** The panel's edited element and state (null: nothing forced). */
export function setForced(f: Forced) {
  if (forced?.sectionId === f?.sectionId && forced?.el === f?.el && forced?.st === f?.st) return
  forced = f
  for (const l of listeners) l()
}

function useForced(sectionId: string): { id: string; st: State } | null {
  const f = useSyncExternalStore(subscribe, () => forced, () => null)
  return f && f.sectionId === sectionId && f.st ? { id: f.el, st: f.st } : null
}

export function LocalStyle({ s }: { s: Section }) {
  const force = useForced(s.id)
  const bps = useDesignTokens().breakpoints
  return <style>{nativeLocalCSS(s, 'data-el', { force, bps })}</style>
}

/** The section's global classes on the canvas (patch 0049), before its own local styles. */
export function ClassStyle({ s }: { s: Section }) {
  const b = useB()
  const force = useForced(s.id)
  const bps = useDesignTokens().breakpoints
  const css = sectionClassCSS(s, docClasses(b.doc), 'data-el', { force, bps })
  return css ? <style data-wb-classes="">{css}</style> : null
}
