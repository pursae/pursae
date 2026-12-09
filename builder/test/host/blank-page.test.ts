// @vitest-environment jsdom
/**
 * Patch 0026 (pursae/pursae#312): a new page starts empty or from its own content, never from the
 * product demo; containers take any number of children (appendCell).
 */
import { describe, expect, it } from 'vitest'
import { blankDoc, cellWidth, createLayout, MAX_CELLS } from '@/builder/data'
import { historyReducer, initHistory } from '@/builder/store'
import type { DocState } from '@/builder/types'

const run = (doc: DocState, a: Parameters<typeof historyReducer>[1]) => {
  const h = historyReducer(initHistory(doc), a)
  return h.entries[h.cursor].doc
}

describe('blank page', () => {
  it('has no sections and no demo', () => {
    const d = blankDoc()
    expect(d.sections).toEqual([])
    expect(JSON.stringify(d)).not.toMatch(/Pursae|WordPress|speed of Go/)
  })

  it("turns the page's own plain content into text sections, one per heading", () => {
    const d = blankDoc('<p>Intro <strong>words</strong></p>\n<h2>Hello</h2><p>From the old editor</p><ul><li>One</li></ul><h3>Second</h3><p>More</p>')
    expect(d.sections.map((s) => s.kind)).toEqual(['text', 'text', 'text'])
    expect(d.sections[0].content.title).toBe('')
    expect(d.sections[0].content.body).toContain('<b>words</b>')
    expect(d.sections[1].content.title).toBe('Hello')
    expect(d.sections[1].content.body).toContain('From the old editor')
    expect(d.sections[1].content.body).toContain('<li>One</li>')
    expect(d.sections[2].content.title).toBe('Second')
    expect(blankDoc('   ').sections).toEqual([])
  })

  it('keeps richer content whole as one code section', () => {
    const html = '<h2>Gallery</h2><figure><img src="/a.jpg" alt=""></figure>'
    const d = blankDoc(html)
    expect(d.sections).toHaveLength(1)
    expect(d.sections[0].kind).toBe('code')
    expect(d.sections[0].content.html).toBe(html)
  })
})

describe('containers take any number of children', () => {
  it('appends cells to a flex container and shares the row', () => {
    const s = createLayout('flex', '50-50')
    let doc: DocState = { site: blankDoc().site, sections: [s] }
    doc = run(doc, { type: 'appendCell', id: s.id, cell: 'heading' })
    doc = run(doc, { type: 'appendCell', id: s.id })
    const sec = doc.sections[0]
    expect(sec.items).toHaveLength(4)
    expect(sec.items[2].title).toBe('heading')
    expect(sec.items[3].title).toBe('')
    expect(cellWidth(sec, 0)).toBe(25)
  })

  it('inserts after a given cell and grows a grid by rows', () => {
    const s = createLayout('grid', 'g2x2')
    let doc: DocState = { site: blankDoc().site, sections: [s] }
    const first = s.items[0].id
    doc = run(doc, { type: 'appendCell', id: s.id, cell: 'button', after: first })
    const sec = doc.sections[0]
    expect(sec.items).toHaveLength(5)
    expect(sec.items[1].title).toBe('button')
    expect(sec.box?.gridRows).toBe(3)
  })

  it('stops at MAX_CELLS', () => {
    const s = createLayout('flex', '50-50')
    let doc: DocState = { site: blankDoc().site, sections: [s] }
    for (let i = 0; i < MAX_CELLS + 3; i++) doc = run(doc, { type: 'appendCell', id: s.id })
    expect(doc.sections[0].items).toHaveLength(MAX_CELLS)
  })
})
