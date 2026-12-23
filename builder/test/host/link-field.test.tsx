import { describe, expect, it } from 'vitest'
import { linkMode, popupHref } from '@/builder/LinkField'
import { createSection, initialDoc } from '@/builder/data'
import { deviceChange } from '@/builder/deviceStyle'
import { DYN_DEFS } from '@/builder/dynamic/model'
import { renderStatic } from '@/builder/live/renderStatic'
import type { DocState, Section } from '@/builder/types'
import { linksWithoutAddress } from '../../host/publish'

const sections = [{ id: 's-a' }, { id: 's-b' }]
const popups = [{ id: 12, title: 'Offer' }]

describe('link field', () => {
  it('picks only sections and popups that exist; a typed anchor stays editable', () => {
    expect(linkMode('', sections, popups)).toBe('')
    expect(linkMode('#s-b', sections, popups)).toBe('#s-b')
    expect(linkMode(popupHref(12), sections, popups)).toBe('#wb-popup-12')
    for (const v of ['#', '#c', '#contact', popupHref(99), '/about/', 'https://']) expect(linkMode(v, sections, popups)).toBe('url')
  })
  it('keeps "new tab" out of the values a device has of its own', () => {
    expect(deviceChange(createSection('hero'), 'cta', 'mobile', 'button', { blank: true })).toMatchObject({ patch: { blank: true }, decls: {} })
  })
})

const base = createSection('hero')
const render = (over: Partial<Section>) => renderStatic({ ...initialDoc, sections: [{ ...base, ...over }] } as DocState, { postId: 1, siteUrl: 'https://x.test', formAction: () => '' }).html

describe('published links', () => {
  const key = Object.keys(base.content).find((k) => base.content[k] === 'Get in touch')!
  it('opens in a new tab only when asked, and never for a place on the page', () => {
    const on = (href: string, blank?: boolean) => render({ content: { ...base.content, [key]: 'Go', [`${key}Href`]: href }, els: blank ? { [key]: { blank } } : {} })
    expect(on('/about/')).toContain('href="/about/"')
    expect(on('/about/')).not.toContain('_blank')
    expect(on('/about/', true)).toMatch(/<a[^>]*href="\/about\/"[^>]*target="_blank"[^>]*rel="noopener noreferrer"/)
    expect(on('#wb-popup-12', true)).not.toContain('_blank')
  })
  it('names the buttons without an address', () => {
    expect(linksWithoutAddress('<a class="x">Get <b>started</b></a><a href="/a">Fine</a><a data-wb-attr="post.url">Dynamic</a><a id="top"></a><abbr>x</abbr><a class="y">Get started</a><a data-wb-el="h">More</a><a href="#" class="z">Q &amp; A</a><a href="#faq">Jump</a>')).toEqual(['Get started', 'More', 'Q & A'])
  })
})

describe('widget titles', () => {
  it('team, icon box and content carousel print headings', async () => {
    const { ContentWidget } = await import('@/builder/dynamic/content')
    const { renderToStaticMarkup } = await import('react-dom/server')
    const m = { live: true } as Parameters<typeof ContentWidget>[0]['m']
    const out = (w: 'team' | 'icon-box' | 'content-carousel', tag?: string) => renderToStaticMarkup(<ContentWidget w={w} id="x" m={m} d={{ ...DYN_DEFS[w].defaults, rows: [{ title: 'Ada' }], ...(tag && { tag }) } as Parameters<typeof ContentWidget>[0]['d']} />)
    for (const w of ['team', 'icon-box', 'content-carousel'] as const) {
      expect(out(w)).toMatch(/<h3[^>]*>Ada<\/h3>/)
      expect(out(w, 'h2')).toMatch(/<h2[^>]*>Ada<\/h2>/)
      expect(out(w, 'script')).toMatch(/<h3/)
    }
  })
})
