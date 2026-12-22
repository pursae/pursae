import { createContext, useContext, useSyncExternalStore, type ReactNode } from 'react'
import { getHost } from '../host'
import { useLive } from '../live/ctx'
import { SAMPLE_DYNAMIC } from './sample'
import type { DynContext, DynPost } from './types'

/*
 * Where dynamic widgets get their data:
 *
 *  - editor (and previews, thumbnails): the host's sample data (BuilderHost.dynamic, kept current
 *    through onDynamic), else the built-in SAMPLE_DYNAMIC; a DynCtx provider can override both;
 *  - live (renderStatic): placeholders only (contract §11.5): the server fills them per request;
 *  - live with RenderOptions.sample (fixtures and the parity suite only): the placeholder markup
 *    filled with that sample, i.e. what the server would send for it.
 */

/** Overrides the host's sample data below it (tests, thumbnails of a fixed context). */
export const DynCtx = createContext<DynContext | null>(null)

/** The post a loop card is drawn for; post widgets read it before the view's own post. */
export const LoopPostCtx = createContext<DynPost | null>(null)

const subscribe = (cb: () => void) => getHost().onDynamic?.(() => cb()) ?? (() => {})
const read = () => getHost().dynamic?.() ?? SAMPLE_DYNAMIC

/** The editor's sample data: a DynCtx provider, else the host's, else the built-in sample. */
export function useDynamic(): DynContext {
  const over = useContext(DynCtx)
  const fromHost = useSyncExternalStore(subscribe, read, read)
  return over ?? fromHost
}

export interface DynMode {
  /** Drawing for the published page (renderStatic). */
  live: boolean
  /** Emit placeholders (data-wb-slot …) instead of values: live without a sample. */
  ph: boolean
  /** Sample data (editor, or a live sample render); placeholders still read the site URL from it. */
  ctx: DynContext
  /** The post post-widgets show: the loop card's post, else the view's post. */
  post: DynPost | null
  /** Home URL without a trailing slash (search form action). */
  home: string
}

export function useDyn(): DynMode {
  const live = useLive()
  const editor = useDynamic()
  const loopPost = useContext(LoopPostCtx)
  const ctx = live ? (live.sample ?? editor) : editor
  return {
    live: !!live,
    ph: !!live && !live.sample,
    ctx,
    post: loopPost ?? ctx.post,
    home: (live ? live.siteUrl : ctx.site.home).replace(/\/+$/, ''),
  }
}

/* ---------- Slot helpers: one element tree, values or placeholders ---------- */

type Props = Record<string, unknown>

/** A text slot: the value as children, or data-wb-slot (the server writes the escaped text). */
export function txt(m: DynMode, slot: string, value: string | number | undefined | null): Props {
  return m.ph ? { 'data-wb-slot': slot } : { children: value ?? '' }
}

/** An HTML slot: trusted markup from the host / the server's core generators. */
export function html(m: DynMode, slot: string, value: string | undefined | null): Props {
  return m.ph ? { 'data-wb-slot': slot } : { dangerouslySetInnerHTML: { __html: value ?? '' } }
}

/** An attribute slot: the attributes, or data-wb-slot (the element keeps its content). */
export function attr(m: DynMode, slot: string, values: Props): Props {
  return m.ph ? { 'data-wb-slot': slot } : values
}

/**
 * Conditional element: placeholders carry data-wb-if / data-wb-if-not and stay in the markup;
 * with values the element is drawn only when `has` says so.
 */
export function When({ m, slot, has, not, children }: { m: DynMode; slot: string; has: boolean; not?: boolean; children: (p: Props) => ReactNode }) {
  if (m.ph) return <>{children(not ? { 'data-wb-if-not': slot } : { 'data-wb-if': slot })}</>
  return (not ? !has : has) ? <>{children({})}</> : null
}
