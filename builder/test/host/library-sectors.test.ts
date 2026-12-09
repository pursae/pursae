// @vitest-environment jsdom
/**
 * Patch 0041: the sector filter of the design library and the sector designs. No design id of 0040 may
 * disappear (themes and saved pages reference them), every sector has designs in the main kinds, and
 * every new design renders on the site from its sample copy.
 */
import { describe, expect, it } from 'vitest'
import { initialDoc } from '@/builder/data'
import { renderStatic } from '@/builder/live/renderStatic'
import type { DocState, Section, SectionKind } from '@/builder/types'
import { LIBRARY, SECTORS, applyVariant, createVariantSection, findVariant, sectorLabel, variantCatalog, variantsOf } from '@/builder/variants'
import { SECTORS_OF } from '@/builder/variants/sectors'
import { createSection } from '@/builder/data'

/** Design ids of every kind as of patch 0040. */
const IDS_0040: Record<string, string[]> = {
  nav: ['default', 'centered-logo', 'split', 'transparent', 'glass-sticky', 'pill', 'mega', 'announce', 'search', 'two-cta', 'dark-solid', 'minimal', 'drawer', 'double-row', 'shop', 'brand-bar', 'editorial', 'boxed', 'tabs'],
  hero: ['default', 'split-right', 'split-left', 'big-type', 'bg-image', 'video', 'mesh', 'product', 'email', 'stats', 'logos', 'collage', 'editorial', 'neon', 'app', 'testimonial', 'layered', 'minimal', 'bento'],
  footer: ['default', 'columns', 'big-cta', 'newsletter', 'one-line', 'centered-social', 'mega-dark', 'app-badges', 'contact-map', 'wordmark', 'brand', 'editorial', 'card', 'two-tone', 'sitemap', 'status-bar', 'creator', 'glass', 'big-links'],
  features: ['default', 'bento', 'icon-list', 'big-numbers', 'sticky', 'glass', 'gradient-border', 'minimal', 'metrics', 'divided', 'checklist', 'image-list', 'tabs', 'editorial', 'bars', 'gallery', 'carousel', 'pricing', 'compare'],
  media: ['default', 'overlap-card', 'full-bleed', 'stat-card', 'browser', 'arch', 'stacked', 'dark-split', 'collage', 'quote', 'checklist', 'video', 'editorial'],
  steps: ['default', 'timeline', 'timeline-h', 'big-number', 'zigzag', 'chevrons', 'progress', 'split', 'minimal-list', 'glass', 'checklist', 'roadmap'],
  quote: ['default', 'centered-xl', 'split-photo', 'stars-card', 'spotlight', 'pull-quote', 'social-post', 'video', 'logo-quote', 'giant-mark', 'gradient-card', 'minimal-line', 'stats', 'portrait'],
  faq: ['default', 'centered', 'grid-open', 'plus-cards', 'numbered', 'sidebar-cta', 'dark', 'bordered', 'minimal', 'chat', 'tabs', 'search'],
  cta: ['default', 'split', 'card', 'dark', 'image', 'strip'],
  form: ['default', 'card-center', 'contact-list', 'dark', 'image', 'underline', 'newsletter', 'booking', 'map', 'steps', 'chat', 'faq-notes'],
  banner: ['default', 'brand-arrow', 'new-pill', 'gradient', 'ticker', 'countdown', 'notice', 'floating-pill', 'icon-left', 'split', 'dismiss', 'sparkle', 'spacer', 'line', 'social'],
}

const NEW_IDS: Record<string, string[]> = {
  nav: ['info-bar', 'appointment', 'overlay-cta', 'bistro'],
  hero: ['restaurant', 'trust', 'event', 'course'],
  footer: ['hours', 'newsletter-big', 'legal'],
  features: ['menu', 'service-prices', 'team', 'projects', 'agenda', 'products', 'pricing-tiers'],
  media: ['story', 'before-after', 'mosaic'],
  form: ['reservation', 'consultation', 'contact-cards'],
  cta: ['dual', 'call', 'gradient'],
  quote: ['review-cards', 'photo-overlay'],
}

const docOf = (sections: Section[]): DocState => ({ ...initialDoc, sections }) as unknown as DocState
const render = (s: Section) => renderStatic(docOf([s]), { postId: 1, formAction: (id) => `https://x.test/forms/${id}`, siteUrl: 'https://x.test' })

describe('design library sectors (0041)', () => {
  it('keeps every design id of 0040 and has no duplicate ids', () => {
    for (const [kind, ids] of Object.entries(IDS_0040)) {
      const now = variantsOf(kind as SectionKind).map((v) => v.id)
      for (const id of ids) expect(now, `${kind}/${id}`).toContain(id)
    }
    for (const k of LIBRARY) {
      const ids = k.variants.map((v) => v.id)
      expect(new Set(ids).size, k.kind).toBe(ids.length)
    }
  })

  it('has the new designs, each with sectors, a blurb and sample copy', () => {
    let n = 0
    for (const [kind, ids] of Object.entries(NEW_IDS))
      for (const id of ids) {
        const v = findVariant(kind as SectionKind, id)
        expect(v, `${kind}/${id}`).toBeTruthy()
        expect(typeof v!.C).toBe('function')
        expect(v!.sectors?.length, `${kind}/${id} sectors`).toBeGreaterThan(0)
        expect(v!.blurb.length).toBeGreaterThan(20)
        expect(v!.sample, `${kind}/${id} sample`).toBeTruthy()
        n++
      }
    expect(n).toBeGreaterThanOrEqual(28)
  })

  it('tags only designs that exist, with known sectors', () => {
    for (const [kind, map] of Object.entries(SECTORS_OF))
      for (const [id, list] of Object.entries(map!)) {
        expect(findVariant(kind as SectionKind, id), `${kind}/${id}`).toBeTruthy()
        for (const x of list) expect(SECTORS).toContain(x)
      }
    for (const k of LIBRARY) for (const v of k.variants) for (const x of v.sectors ?? []) expect(SECTORS, `${k.kind}/${v.id}`).toContain(x)
  })

  it('gives every sector at least three designs in each main kind', () => {
    for (const kind of ['nav', 'hero', 'footer', 'features'] as SectionKind[])
      for (const x of SECTORS) expect(variantsOf(kind).filter((v) => v.sectors?.includes(x)).length, `${kind} · ${x}`).toBeGreaterThanOrEqual(3)
    for (const kind of ['media', 'form', 'cta', 'quote'] as SectionKind[])
      for (const x of SECTORS) expect(variantsOf(kind).filter((v) => v.sectors?.includes(x)).length, `${kind} · ${x}`).toBeGreaterThanOrEqual(2)
    for (const x of SECTORS) expect(sectorLabel(x)).toBeTruthy()
  })

  it('lists sectors in the AI catalogue', () => {
    expect(variantCatalog()).toMatch(/menu=[^,]+\[[^\]]*· Restaurant/)
  })

  it('uses the sample copy only for new sections; switching a section keeps its texts', () => {
    const fresh = createVariantSection('features', 'menu')
    expect(fresh.items[0].title).toMatch(/\d/)
    expect(fresh.content.image).toContain('unsplash')
    const mine = createSection('features')
    mine.content = { ...mine.content, title: 'My own title' }
    const switched = applyVariant(mine, 'menu')
    expect(switched.content.title).toBe('My own title')
    expect(switched.items.map((i) => i.title)).toEqual(mine.items.map((i) => i.title))
    // Pre-0041 designs are unchanged: no sample, the kind's defaults.
    expect(findVariant('nav', 'editorial')?.sample).toBeUndefined()
    expect(createVariantSection('nav', 'editorial').content.brand).toBe(createSection('nav').content.brand)
  })

  it('renders every new design on the site without hidden content', () => {
    for (const [kind, ids] of Object.entries(NEW_IDS))
      for (const id of ids) {
        const s = createVariantSection(kind as SectionKind, id)
        const out = render(s)
        expect(out.html.length, `${kind}/${id}`).toBeGreaterThan(200)
        expect(out.html, `${kind}/${id}`).not.toMatch(/opacity:\s*0[;"]/)
        // The sample copy reaches the page.
        const sample = Object.values(findVariant(kind as SectionKind, id)!.sample!.content ?? {}).find((v) => /^[A-Z][a-z]+ [a-z]/.test(v))
        if (sample) expect(out.html, `${kind}/${id}`).toContain(sample.replace(/&/g, '&amp;').replace(/'/g, '&#x27;').split('\n')[0])
      }
  })

  it('publishes working form fields for the new form designs', () => {
    const names = (id: string) => [...render(createVariantSection('form', id)).html.matchAll(/<(?:input|select|textarea)[^>]*name="([^"]+)"/g)].map((m) => m[1]).filter((n) => !n.startsWith('wb_'))
    expect(names('reservation')).toEqual(['date', 'choice', 'name', 'phone', 'email', 'message'])
    expect(names('consultation')).toEqual(['name', 'phone', 'email', 'choice', 'message'])
    expect(names('contact-cards')).toEqual(['name', 'email', 'message'])
  })
})
