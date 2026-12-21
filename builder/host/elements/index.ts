/**
 * The element editor (builder/host/elements): installs the canvas and the navigator branch through
 * the builder's elements seam (patch 0020-elements-seam), and the inspector's Content, Style and
 * Advanced tabs for its elements (ContentPanel, StylePanel: local styles, classes, variables), and
 * Basic mode's block panel and section rows (BasicCode, fields: patch 0024-basic-seam). A page made only of code sections is drawn
 * and edited by it; every other page keeps the builder's own canvas (and code sections in a
 * mixed page keep the per-run frames of patches 0018 / 0019, made static by the frame guard of
 * patch 0021: guard.ts).
 */
import { setElementsSeam } from '@/builder/elementsSeam'
import type { DocState } from '@/builder/types'
import { ElementsCanvas } from './ElementsCanvas'
import { ElementsNav } from './ElementsNav'
import { StyleTab, styleTitle } from './StylePanel'
import { withBindPanel } from './BindPanel'
import { ContentTab } from './ContentPanel'
import { frameGuard } from './guard'
import { BasicCode, basicSummary } from './BasicCode'
import { SectionThumb } from './SectionThumb'
import { guarded, safely } from './boundary'

/** The element editor draws this doc: it has sections and every one is a code section. */
export const handlesDoc = (doc: DocState) => doc.sections.length > 0 && doc.sections.every((s) => s.kind === 'code')

export function installElements() {
  // Each part sits in an error boundary: a design it cannot draw never blanks the whole editor.
  setElementsSeam({
    handles: handlesDoc,
    Canvas: guarded(ElementsCanvas),
    Nav: guarded(ElementsNav),
    Tab: guarded(withBindPanel(StyleTab)),
    Content: guarded(ContentTab),
    title: safely(styleTitle),
    guard: frameGuard,
    Basic: guarded(BasicCode),
    summary: safely(basicSummary),
    Thumb: guarded(SectionThumb),
  })
}
