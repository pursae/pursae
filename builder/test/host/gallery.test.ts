/** Patch 0036: the photo gallery design, its lightbox links on the site, and the "media" runtime feature. */
import { describe, expect, it } from 'vitest'
import { createSection, initialDoc } from '@/builder/data'
import { renderStatic } from '@/builder/live/renderStatic'
import type { DocState, Section } from '@/builder/types'
import { applyVariant, findVariant } from '@/builder/variants'

const docOf = (sections: Section[]): DocState => ({ ...initialDoc, sections }) as unknown as DocState
const render = (s: Section) => renderStatic(docOf([s]), { postId: 1, formAction: () => '', siteUrl: 'https://x.test' })

describe('photo gallery', () => {
  it('is a features design whose cards take a photo', () => {
    expect(findVariant('features', 'gallery')?.itemImages).toBe(true)
  })

  it('links every photo to the lightbox on the site and asks for the runtime', () => {
    const s = applyVariant(createSection('features'), 'gallery')
    s.items = s.items.map((i, n) => (n === 0 ? { ...i, image: 'https://example.test/a.jpg' } : i))
    const out = render(s)
    expect(out.html.match(/data-wb-lightbox="/g)?.length).toBe(s.items.length)
    expect(out.html).toContain('href="https://example.test/a.jpg"')
    expect(out.features).toContain('media')
  })

  it('also loads the runtime for a map on a page without a form', () => {
    const s = applyVariant(createSection('form'), 'map')
    s.content = { ...s.content, mapAt: '41.0082, 28.9784' }
    const out = render(s)
    expect(out.html).toContain('data-wb-map=')
    expect(out.features).toContain('media')
  })

  it('leaves pages without photos or maps alone', () => {
    expect(render(createSection('features')).features).not.toContain('media')
  })
})
