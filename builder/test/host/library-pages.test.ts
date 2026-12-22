// @vitest-environment jsdom
/** Patch 0057: ready-made pages of the design library, and pages saved as templates. */
import { describe, expect, it } from 'vitest'
import { createSection, initialDoc } from '@/builder/data'
import { renderStatic } from '@/builder/live/renderStatic'
import type { DocState, SavedComponent } from '@/builder/types'
import { findVariant } from '@/builder/variants'
import { PAGE_CATS, PAGE_TEMPLATES, createPage, hasOwnContent, isSavedPage, packPage, pageDoc, savedPageSections } from '@/builder/variants/pages'

const doc = (kinds: Parameters<typeof createSection>[0][]): DocState => ({ ...initialDoc, sections: kinds.map((k) => createSection(k)) })
const kinds = (d: DocState) => d.sections.map((s) => s.kind)

describe('page templates', () => {
  it('uses designs that exist, in a known group, with unique ids', () => {
    expect(new Set(PAGE_TEMPLATES.map((p) => p.id)).size).toBe(PAGE_TEMPLATES.length)
    for (const p of PAGE_TEMPLATES) {
      expect(PAGE_CATS.some((c) => c.id === p.cat), p.id).toBe(true)
      for (const [kind, design] of p.sections) expect(findVariant(kind, design)?.id, `${p.id}: ${kind}/${design}`).toBe(design)
    }
    for (const id of ['about', 'contact', 'services', 'pricing', 'team', 'faq', 'careers', 'coming-soon', 'maintenance']) expect(PAGE_TEMPLATES.some((p) => p.id === id), id).toBe(true)
  })

  it('renders every page on the site', () => {
    for (const p of PAGE_TEMPLATES) {
      const out = renderStatic({ ...initialDoc, sections: createPage(p) }, { postId: 1, formAction: () => '/f', siteUrl: 'https://example.com' })
      for (const [, , texts] of p.sections) if (texts?.eyebrow) expect(out.html.toLowerCase(), p.id).toContain(texts.eyebrow.toLowerCase().replace(/&/g, '&amp;'))
      expect(out.html.length, p.id).toBeGreaterThan(300)
    }
  })

  it('replaces the content and keeps header, footer and page slot', () => {
    const p = PAGE_TEMPLATES.find((x) => x.id === 'about')!
    const fresh = createPage(p)
    expect(kinds(pageDoc(doc(['nav', 'hero', 'text', 'footer']), fresh, 'replace'))).toEqual(['nav', ...fresh.map((s) => s.kind), 'footer'])
    expect(kinds(pageDoc(doc(['nav', 'text', 'footer']), fresh, 'add'))).toEqual(['nav', 'text', ...fresh.map((s) => s.kind), 'footer'])
    expect(hasOwnContent(doc(['nav', 'footer']))).toBe(false)
  })

  it('saves a page as one library entry and unpacks it', () => {
    const d = doc(['nav', 'hero', 'faq', 'footer'])
    const section = packPage(d, 'Mine')!
    const saved: SavedComponent = { id: '1', name: 'Mine', section }
    expect(isSavedPage(saved)).toBe(true)
    expect(savedPageSections(saved).map((s) => s.kind)).toEqual(['hero', 'faq'])
    expect(savedPageSections(saved)[0].content).toEqual(d.sections[1].content)
    expect(isSavedPage({ id: '2', name: 'x', section: createSection('layout') })).toBe(false)
    expect(packPage(doc(['nav', 'footer']), 'x')).toBeNull()
  })
})
