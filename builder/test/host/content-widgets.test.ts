// @vitest-environment jsdom
/** Patch 0053: content widgets (static cells) and the parts of the runtime that complete them. */
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createLayout, createSection, initialDoc } from '@/builder/data'
import { groupNumber, tableRows } from '@/builder/dynamic/content'
import { DYN_DEFS, DYN_WIDGET_GROUPS, PAGE_LOOP_ID, dynDefaults, loopQuery, showsAnywhere, type DynGroup } from '@/builder/dynamic/model'
import { renderStatic } from '@/builder/live/renderStatic'
import type { DocState, DynSettings, DynWidget } from '@/builder/types'

const ids = (Object.keys(DYN_DEFS) as DynWidget[]).filter((w) => DYN_DEFS[w].group === 'content')

function render(title: DynWidget, dyn: DynSettings) {
  const g = createLayout('grid', 'g2x2')
  g.items = [{ id: 'c_1', title, text: '', dyn }]
  return renderStatic({ ...initialDoc, sections: [g] } as unknown as DocState, { postId: 1, formAction: () => '', siteUrl: 'https://x.test' })
}

async function run(html: string) {
  document.body.innerHTML = html
  vi.resetModules()
  await import('@/builder/live/runtime')
}

afterEach(() => {
  document.body.innerHTML = ''
})

describe('content widgets', () => {
  it('offers Posts on a page, listing the newest posts instead of the posts of a view', () => {
    const posts = DYN_WIDGET_GROUPS.find((g) => g.dynamic === 'content')?.items.find((i) => i.id === PAGE_LOOP_ID)
    expect(posts?.payload.kind).toBe('loop')
    const section = createSection('loop', posts?.payload.content)
    expect(loopQuery(section.content)).toMatchObject({ source: 'query', postType: 'post', orderBy: 'date', order: 'desc', perPage: '6' })
    expect(section.items[0]?.sub).toBeTruthy()
    expect(showsAnywhere('content')).toBe(true)
  })

  it('are listed on every page and draw something as added', () => {
    expect(ids).toHaveLength(15)
    expect(['content', 'plugin', 'site'].every((g) => showsAnywhere(g as DynGroup))).toBe(true)
    expect(showsAnywhere('post')).toBe(false)
    const items = DYN_WIDGET_GROUPS.find((g) => g.dynamic === 'content')?.items ?? []
    expect(items.filter((i) => i.id !== PAGE_LOOP_ID).map((i) => i.payload.cell)).toEqual(ids)
    for (const w of ids) expect(render(w, dynDefaults(w)).html, w).toMatch(/class="ed/)
  })

  it('ask for the runtime only when they need it', () => {
    for (const w of ids) expect(render(w, dynDefaults(w)).features.includes('media'), w).toBe(['counter', 'before-after', 'toc', 'social-share', 'logo-carousel', 'content-carousel'].includes(w))
  })

  it('escape texts and drop unsafe links', () => {
    const html = render('dual-button', { rows: [{ title: '<img src=x onerror=1>', href: 'javascript:alert(1)' }] }).html
    expect(html).not.toContain('<img src=x')
    expect(html).not.toContain('javascript:')
  })

  it('format numbers and tables', () => {
    expect(groupNumber(1234567.5, ',')).toBe('1,234,567.5')
    expect(groupNumber(1234.5, '.')).toBe('1.234,5')
    expect(groupNumber(999, ',')).toBe('999')
    expect(tableRows('a | b\n\n1|2')).toEqual([['a', 'b'], ['1', '2']])
  })
})

describe('content widget runtime', () => {
  it('lists the headings of the page and shows the box', async () => {
    const nav = render('toc', { text: 'Contents', max: 3 }).html
    expect(nav).toMatch(/<nav[^>]*hidden/)
    await run(nav.replace(/<\/div>\s*$/, '<h2>One</h2><h3>Two</h3><h4>Deep</h4><h2 id="own">Three</h2></div>'))
    const links = [...document.querySelectorAll<HTMLAnchorElement>('[data-wb-toc] a')]
    expect(links.map((a) => a.textContent)).toEqual(['One', 'Two', 'Three'])
    expect(links[2].getAttribute('href')).toBe('#own')
    expect(document.querySelector<HTMLElement>('[data-wb-toc]')!.hidden).toBe(false)
  })

  it('moves the before / after handle with the keyboard', async () => {
    await run(render('before-after', { rows: [{ title: 'A' }, { title: 'B' }] }).html)
    const h = document.querySelector<HTMLElement>('[data-wb-compare-handle]')!
    h.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true }))
    expect(h.getAttribute('aria-valuenow')).toBe('55')
    h.dispatchEvent(new KeyboardEvent('keydown', { key: 'End', bubbles: true }))
    expect(h.style.left).toBe('100%')
  })

  it('fills the share links with the page address', async () => {
    await run(render('social-share', { networks: ['x', 'email', 'nope'] }).html)
    const [x, mail, ...rest] = [...document.querySelectorAll<HTMLAnchorElement>('[data-wb-share]')]
    expect(rest).toHaveLength(0)
    expect(x.href).toContain('https://x.com/intent/post?url=' + encodeURIComponent(location.href))
    expect(x.rel).toContain('noopener')
    expect(mail.href).toMatch(/^mailto:/)
  })
})
