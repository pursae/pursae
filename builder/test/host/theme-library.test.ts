// @vitest-environment jsdom
/** The theme library's search and lists, the preview's composition and the choice of parts. */
import { describe, expect, it, vi } from 'vitest'
import { createSection, initialDoc } from '@/builder/data'
import type { RestClient } from '../../host/rest'
import { ThemeLibraryController, filterThemes, previewDoc, type PreviewPart, type ThemeCard } from '../../host/theme-library'

const card = (slug: string, category: string, over: Partial<ThemeCard> = {}): ThemeCard => ({
  slug, name: slug, description: '', version: '1.0.0', category, screenshot: '', menus: 2, images: 0, store: false, imported: false,
  templates: [{ key: 'layout', type: 'layout', label: 'Layout' }, { key: 'archive', type: 'archive', label: 'Archive' }], pages: [{ key: 'about', label: 'About' }], ...over,
})
const doc = (...kinds: Parameters<typeof createSection>[0][]) => ({ ...initialDoc, sections: kinds.map((k) => createSection(k)) })

describe('theme library', () => {
  it('filters by text, category and list', () => {
    const all = [card('Café', 'Food'), card('Law', 'Business'), card('Bakery', 'Food')]
    const s = { query: '', category: '', view: 'all' as const, favorites: ['Law'], recent: ['Bakery', 'Café'] }
    expect(filterThemes(all, { ...s, query: 'cafe' }).map((x) => x.slug)).toEqual(['Café'])
    expect(filterThemes(all, { ...s, category: 'Food' })).toHaveLength(2)
    expect(filterThemes(all, { ...s, view: 'favorites' }).map((x) => x.slug)).toEqual(['Law'])
    expect(filterThemes(all, { ...s, view: 'recent' }).map((x) => x.slug)).toEqual(['Bakery', 'Café'])
  })

  it('previews a part inside the site layout, or between header and footer', () => {
    const part = (key: string, type: string, d: PreviewPart['doc']): PreviewPart => ({ key, type, label: key, doc: d })
    const kinds = (parts: PreviewPart[]) => previewDoc(parts, 'home')!.sections.map((x) => x.kind)
    const home = part('home', 'front-page', doc('hero', 'faq'))
    expect(kinds([part('l', 'layout', doc('nav', 'slot', 'footer')), home])).toEqual(['nav', 'hero', 'faq', 'footer'])
    expect(kinds([part('h', 'header', doc('nav')), home, part('f', 'footer', doc('footer'))])).toEqual(['nav', 'hero', 'faq', 'footer'])
  })

  it('imports only the chosen parts and leaves the menus out when asked', async () => {
    const request = vi.fn(async (_method: string, path: string, _opts?: unknown) => ({
      data: path.endsWith('/import') ? { mode: 'replace', templates: [], pages: [], media: 0 } : path.endsWith('/finish') ? { disabled: [], menus: 0, pages: [] } : {},
    }))
    const c = new ThemeLibraryController({ rest: { request } as unknown as RestClient, boot: { links: { site: 'https://x.test' }, rendererVersion: 1, rest: { root: '' } }, loadRenderer: (async () => ({})) as never })
    const it = card('law', 'Business')
    c.select(it)
    c.togglePart('t:layout', false)
    c.setMenus(false)
    expect(c.chosen()).toEqual({ templates: ['archive'], pages: ['about'] })
    await c.run()
    const body = (end: string) => (request.mock.calls.find((x) => x[1].endsWith(end))![2] as { json: Record<string, unknown> }).json
    expect(body('/import')).toEqual({ mode: 'replace', pages: true, parts: { templates: ['archive'], pages: ['about'] } })
    expect(body('/finish').menus).toBe(false)
    expect(c.getState().phase).toBe('done')
    const n = request.mock.calls.length
    c.select(it)
    for (const id of ['t:layout', 't:archive', 'p:about']) c.togglePart(id, false)
    const before = request.mock.calls.filter((x) => x[1].endsWith('/import')).length
    await c.run()
    expect(request.mock.calls.filter((x) => x[1].endsWith('/import'))).toHaveLength(before)
    expect(n).toBeGreaterThan(0)
  })

  it('lists the links that lead nowhere, and copes with a server that does not send them', async () => {
    const broken = [{ title: 'Home', edit: '/wp-admin/x', links: ['/services/'] }]
    let sent: unknown = broken
    const request = vi.fn(async (_method: string, path: string, _opts?: unknown) => ({
      data: path.endsWith('/import') ? { mode: 'replace', templates: [], pages: [], media: 0 } : path.endsWith('/finish') ? { disabled: [], menus: 0, pages: [], broken: sent } : {},
    }))
    const c = new ThemeLibraryController({ rest: { request } as unknown as RestClient, boot: { links: { site: 'https://x.test' }, rendererVersion: 1, rest: { root: '' } }, loadRenderer: (async () => ({})) as never })
    c.select(card('law', 'Business'))
    await c.run()
    expect(c.getState().result?.broken).toEqual(broken)
    sent = undefined
    c.select(card('law', 'Business'))
    await c.run()
    expect(c.getState().result?.broken).toEqual([])
  })
})
