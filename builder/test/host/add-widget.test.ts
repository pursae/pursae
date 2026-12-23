// @vitest-environment jsdom
/** The widget panel: a click adds the one element it names, into the selected cell or form. */
import { describe, expect, it } from 'vitest'
import { placeInSelection, sectionFor, selectedCell } from '@/builder/addWidget'
import { MAX_CELLS, WIDGET_GROUPS, createLayout, initialDoc } from '@/builder/data'
import { renderStatic } from '@/builder/live/renderStatic'
import type { DocState, Item, Section } from '@/builder/types'
import { parseFormFields } from '@/builder/variants/form-fields'

const all = WIDGET_GROUPS.flatMap((g) => g.items)
const payload = (id: string) => all.find((w) => w.id === id)!.payload
const docOf = (...sections: Section[]): DocState => ({ ...initialDoc, sections })
const html = (s: Section) => new DOMParser().parseFromString(renderStatic(docOf(s), { postId: 1, formAction: () => 'https://x.test/f', siteUrl: 'https://x.test' }).html, 'text/html')
const cell = (s: Section, sel = 0) => ({ sectionId: s.id, el: `items.${s.items[sel].id}.text` })

describe('one element from the widget panel', () => {
  it('is that element alone when nothing is selected', () => {
    for (const [id, type] of [['heading', 'heading'], ['paragraph', 'text'], ['button', 'button'], ['image', 'image'], ['svg', 'image'], ['accordion', 'toggle']] as const) {
      const s = sectionFor(payload(id))
      expect(s.kind, id).toBe('layout')
      expect(s.items.map((i) => i.title), id).toEqual([type])
    }
    const button = html(sectionFor(payload('button')))
    expect(button.querySelectorAll('h1, h2, h3, p')).toHaveLength(0)
    expect(button.querySelectorAll('a, button')).toHaveLength(1)
  })

  it('fills the selected empty cell, and goes after a filled one', () => {
    const row = createLayout('flex', '50-50')
    const a = placeInSelection(docOf(row), cell(row, 1), payload('heading'))!
    expect(a.doc.sections).toHaveLength(1)
    expect(a.doc.sections[0].items.map((i) => i.title)).toEqual(['', 'heading'])
    expect(a.select).toEqual(cell(row, 1))
    const b = placeInSelection(a.doc, a.select, payload('button'))!
    expect(b.doc.sections[0].items.map((i) => i.title)).toEqual(['', 'heading', 'button'])
    expect(b.select.el).toBe(`items.${b.doc.sections[0].items[2].id}.text`)
    // The container itself: its first empty cell; without one, a section of its own.
    const c = placeInSelection(b.doc, { sectionId: row.id }, payload('counter'))!
    expect(c.doc.sections[0].items[0]).toMatchObject({ title: 'counter' })
    expect(c.doc.sections[0].items[0].dyn?.value).toBeGreaterThan(0)
    expect(placeInSelection(c.doc, { sectionId: row.id }, payload('counter'))).toBeNull()
  })

  it('puts a video and a tabs container into a cell too, and keeps ready blocks as sections', () => {
    const col = createLayout('flex', 'col')
    const video = placeInSelection(docOf(col), cell(col), payload('video'))!
    const sub = video.doc.sections[0].items[0].sub!
    expect([sub.kind, sub.content.video]).toEqual(['image', '1'])
    expect(video.select).toEqual({ sectionId: sub.id })
    // With the nested section selected, the next element lands after its cell.
    const next = placeInSelection(video.doc, video.select, payload('heading'))!
    expect(next.doc.sections[0].items.map((i) => i.title)).toEqual(['layout', 'heading'])
    const tabs = placeInSelection(docOf(col), cell(col), payload('tabs'))!.doc.sections[0].items[0].sub!
    expect([tabs.kind, tabs.content.view, tabs.items.length]).toEqual(['layout', 'tabs', 2])
    expect(sectionFor(payload('tabs')).content.view).toBe('tabs')
    const line = placeInSelection(docOf(col), cell(col), payload('divider'))!.doc.sections[0].items[0].sub!
    expect([line.kind, line.content.variant, line.name]).toEqual(['banner', 'line', payload('divider').label])
    expect(html({ ...col, items: [{ ...col.items[0], title: 'layout', text: '', sub: line }] }).querySelectorAll('hr')).toHaveLength(1)
    for (const id of ['faq', 'pricing', 'call', 'form']) expect(placeInSelection(docOf(col), cell(col), payload(id)), id).toBeNull()
  })

  it('respects the container limits', () => {
    const full = createLayout('flex', 'col')
    full.items = Array.from({ length: MAX_CELLS }, (_, i): Item => ({ id: `c${i}`, title: 'text', text: 'x' }))
    expect(placeInSelection(docOf(full), cell(full), payload('heading'))).toBeNull()
    expect(selectedCell(docOf(full), null)).toBeNull()
    const grid = createLayout('grid', 'g2c')
    grid.items = grid.items.map((i) => ({ ...i, title: 'text', text: 'x' }))
    expect(placeInSelection(docOf(grid), cell(grid), payload('heading'))!.doc.sections[0].box?.gridRows).toBe(2)
  })
})

describe('form fields from the widget panel', () => {
  it('make a form with that one field, and join the selected custom form', () => {
    const form = sectionFor(payload('email'))
    expect([form.kind, form.content.variant]).toEqual(['form', 'custom'])
    expect(parseFormFields(form.content.formFields).map((f) => f.type)).toEqual(['email'])
    const two = placeInSelection(docOf(form), { sectionId: form.id }, payload('select'))!
    expect(two.doc.sections).toHaveLength(1)
    expect(parseFormFields(two.doc.sections[0].content.formFields).map((f) => f.type)).toEqual(['email', 'select'])
    const page = html(two.doc.sections[0])
    expect(page.querySelectorAll('form')).toHaveLength(1)
    expect(page.querySelectorAll('form input[type=email], form select')).toHaveLength(2)
    // A ready-made form's fields are its design's: a new form comes below it.
    const ready = sectionFor(payload('form'))
    expect(placeInSelection(docOf(ready), { sectionId: ready.id }, payload('select'))).toBeNull()
  })
})
