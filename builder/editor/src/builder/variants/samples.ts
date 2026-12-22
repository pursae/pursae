import type { DocState, Section, SectionKind } from '../types'
import { applyVariant, createVariantSection, findVariant } from './index'

const cache = new Map<string, Section>()

/** Stable demo section of a design (default content), so thumbnails can be memoized. */
export function demoSection(kind: SectionKind, id: string): Section {
  const key = `${kind}:${id}`
  if (!cache.has(key)) cache.set(key, createVariantSection(kind, id))
  return cache.get(key)!
}

/**
 * Sections a thumbnail shows. A see-through header sits on the page's hero so it reads right; every
 * other header is shown alone, so the cropped frame is the bar itself and the designs tell apart.
 */
export function samplePage(kind: SectionKind, id: string, doc: DocState, source?: Section): Section[] {
  const s = source ? applyVariant(source, id) : demoSection(kind, id)
  if (kind === 'nav' && findVariant('nav', id)?.style?.bg === 'transparent') return [s, doc.sections.find((x) => x.kind === 'hero') ?? demoSection('hero', 'default')]
  return [s]
}

/** Thumbnail geometry per kind: page width rendered, frame aspect (h / w) and which end is kept when cropped. */
export function frameOf(kind: SectionKind, mobile: boolean): { width: number; ratio: number; anchor: 'top' | 'bottom' } {
  const width = mobile ? 400 : 1280
  if (kind === 'nav') return { width, ratio: mobile ? 0.42 : 0.11, anchor: 'top' }
  if (kind === 'footer') return { width, ratio: mobile ? 2 : 0.46, anchor: 'bottom' }
  if (kind === 'banner') return { width, ratio: mobile ? 0.6 : 0.16, anchor: 'top' }
  return { width, ratio: mobile ? 2 : 0.62, anchor: 'top' }
}