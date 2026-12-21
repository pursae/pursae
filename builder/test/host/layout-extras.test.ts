// @vitest-environment jsdom
/** Patch 0058: containers as tabs, conditional sections, list layouts, carousels, breadcrumbs. */
import fs from 'node:fs'
import path from 'node:path'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createLayout, createSection, initialDoc } from '@/builder/data'
import { showIfAttrs } from '@/builder/dynamic/showIf'
import { renderStatic } from '@/builder/live/renderStatic'
import type { DocState, Section } from '@/builder/types'

const draw = (...sections: Section[]) => renderStatic({ ...initialDoc, sections } as unknown as DocState, { postId: 1, formAction: () => '', siteUrl: 'https://x.test' })

function tabs(names: string[], sub?: Section): Section {
  const g = createLayout('grid', 'g2x2')
  g.content.view = 'tabs'
  g.items = names.map((label, i) => (i === 0 && sub ? { id: `c_${label}`, title: 'layout', text: '', label, sub } : { id: `c_${label}`, title: 'text', text: `Panel ${label}`, label }))
  return g
}

async function run(html: string) {
  document.body.innerHTML = html
  vi.resetModules()
  await import('@/builder/live/runtime')
}
afterEach(() => {
  document.body.innerHTML = ''
})

describe('container as tabs', () => {
  it('prints a tab and a panel per cell and asks for the runtime', () => {
    const r = draw(tabs(['one', 'two']))
    expect(r.features).toContain('tabs')
    expect(r.html.match(/ role="tab"/g)).toHaveLength(2)
    expect(r.html).toContain('data-wb-panel="c_two"')
    expect(r.html).toMatch(/data-wb-panel="c_two"[^>]*data-wb-inactive|data-wb-inactive[^>]*data-wb-panel="c_two"/)
  })

  it('switches only its own panels when tabs are nested', async () => {
    await run(draw(tabs(['a', 'b'], tabs(['x', 'y']))).html)
    const tab = (id: string) => document.querySelector<HTMLElement>(`[data-wb-tab="${id}"]`)!
    const off = (id: string) => document.querySelector(`[data-wb-panel="${id}"]`)!.hasAttribute('data-wb-inactive')
    expect([off('c_a'), off('c_b'), off('c_x'), off('c_y')]).toEqual([false, true, false, true])
    tab('c_y').click()
    expect([off('c_a'), off('c_b'), off('c_x'), off('c_y')]).toEqual([false, true, true, false])
    tab('c_b').click()
    expect([off('c_a'), off('c_b'), off('c_y')]).toEqual([true, false, false])
  })
})

describe('conditional sections', () => {
  it('turn into placeholders', () => {
    expect(showIfAttrs(undefined)).toEqual({})
    expect(showIfAttrs({ what: 'field', field: 'bad name', op: 'set' })).toEqual({})
    expect(showIfAttrs({ what: 'field', field: 'price', op: 'gt', value: '10' })).toEqual({ 'data-wb-if': 'post.match', 'data-wb-field': 'price', 'data-wb-match': 'gt:10' })
    expect(showIfAttrs({ what: 'image', op: 'empty' })).toEqual({ 'data-wb-if-not': 'post.image' })
  })

  it('mark the section and a container inside it', () => {
    const outer = tabs(['a'], createLayout('grid', 'g2x2', { nested: true }))
    outer.content.view = ''
    outer.style.showIf = { what: 'field', field: 'price', op: 'set' }
    outer.items[0].sub!.style.showIf = { what: 'image', op: 'set' }
    const { html } = draw(outer)
    expect(html).toMatch(/<section[^>]*data-wb-match="set"/)
    expect(html).toContain('data-wb-if="post.image"')
  })
})

describe('post list layouts', () => {
  it('keep one list with one card template', () => {
    for (const view of ['grid', 'list', 'carousel', 'timeline']) {
      const { html, features } = draw(createSection('loop', { source: 'query', view }))
      expect(html.match(/data-wb-loop="/g), view).toHaveLength(1)
      expect(html.match(/data-wb-loop-item="/g), view).toHaveLength(1)
      expect(features.includes('media'), view).toBe(view === 'carousel')
    }
  })
})

describe('carousel with several cards in view', () => {
  it('stops when the last cards are visible', async () => {
    const g = createLayout('grid', 'g2x2')
    g.items = [{ id: 'c_1', title: 'logo-carousel', text: '', dyn: { columns: 3, rows: [1, 2, 3, 4, 5].map((n) => ({ title: `L${n}` })) } }]
    const at = vi.spyOn(HTMLElement.prototype, 'offsetLeft', 'get').mockImplementation(function (this: HTMLElement) {
      return this.parentElement ? Array.from(this.parentElement.children).indexOf(this) * 100 : 0
    })
    const wide = vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(300)
    await run(draw(g).html)
    const next = document.querySelector<HTMLButtonElement>('[data-wb-carousel-next]')!
    expect(document.querySelector<HTMLElement>('[data-wb-carousel-ui]')!.hidden).toBe(false)
    next.click()
    expect(next.disabled).toBe(false)
    next.click()
    expect(next.disabled).toBe(true)
    at.mockRestore()
    wide.mockRestore()
  })
})

describe('site stylesheet', () => {
  it('scans every file that draws a dynamic widget', () => {
    const dir = path.resolve(process.cwd(), '.work/upstream/src/builder')
    const css = fs.readFileSync(path.join(dir, 'live/site.css'), 'utf8')
    const drawn = fs.readdirSync(path.join(dir, 'dynamic')).filter((f) => f.endsWith('.tsx') && !f.includes('inspector') && f !== 'ctx.tsx')
    expect(drawn).toContain('strip.tsx')
    expect(drawn.filter((f) => !css.includes(`'../dynamic/${f}'`))).toEqual([])
  })
})
