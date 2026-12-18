import type { ComponentType, ReactNode } from 'react'
import type { DocState, Section } from './types'

/**
 * Host seam of the element editor (Pursae Web Builder, builder/host/elements): a page made of code
 * sections is drawn and edited by the host's canvas (one frame with the whole page) and its
 * sections get the host's branch in the navigator. Absent in the standalone builder; then code
 * sections keep CodeSection.tsx.
 */
export interface ElementsSeam {
  /** The host draws this doc's canvas. */
  handles(doc: DocState): boolean
  Canvas: ComponentType
  /** Navigator rows of one code section (the section row included). */
  Nav: ComponentType<{ s: Section }>
  /** The inspector's Style and Advanced tabs for a code section of a page the host draws. */
  Tab?: ComponentType<{ s: Section; tab: 'style' | 'advanced' }>
  /** The inspector's Content tab for that section; fallback is the builder's own (the section's code). */
  Content?: ComponentType<{ s: Section; fallback: ReactNode }>
  /** The inspector's title for that section ("Edit Heading"); null keeps the builder's. */
  title?: (s: Section) => string | null
  /** Basic mode: the editor of a code section, in place of the builder's HTML / Head code fields. */
  Basic?: ComponentType<{ s: Section }>
  /** Basic mode: the section list row of a code section (a name and a line under it); null keeps the builder's. */
  summary?: (s: Section) => { title: string; sub?: string } | null
  /** Basic mode: the section list row's thumbnail of a code section; `fallback` is the builder's kind icon. */
  Thumb?: ComponentType<{ s: Section; size: number; fallback: ReactNode }>
  /**
   * What the per-run code frames of the pages the host does not draw (code sections next to
   * builder sections, CodeSection.tsx) use to draw the design without running it. Absent in the
   * standalone builder: its frames run the design's scripts.
   */
  guard?: FrameGuard
}

/**
 * Static, script-free drawing of a design in a code frame (the host's element editor rules: a
 * neutralised copy in a frame sandboxed without allow-scripts, embeds as placeholders, scripts run
 * only after the author's confirmation for the editor session).
 */
export interface FrameGuard {
  /** The frame's copy of design markup (body or head): nothing in it can run or load a document. */
  copy(markup: string): string
  /** Makes the loaded static frame's document inert once more (whatever a second parse made). */
  sweep(doc: Document): void
  /** Makes one element of the static frame (and what is inside it) inert after an attribute change. */
  neutralEl(el: Element): void
  /** Stylesheet of a static frame (embedded content drawn as placeholders). */
  css(): string
  /** The element a pointer event at (x, y) on `el` is about (an embed placeholder under the pointer). */
  target(doc: Document, el: Element, x: number, y: number): Element
  /**
   * Starts an in-place text edit of el, whose stored markup is srcOuter: returns what gives el's new
   * inner markup, written from the source (null: it cannot be written back).
   */
  beginText(srcOuter: string, el: HTMLElement): () => string | null
  /** Whether the author let the design's scripts run in this editor session (a React hook). */
  useScripts(): boolean
  /** The preview notice when the scripts are not running, with the button that asks. */
  Banner: ComponentType
}

let seam: ElementsSeam | null = null

export function setElementsSeam(next: ElementsSeam | null) {
  seam = next
}

export const elementsSeam = () => seam
