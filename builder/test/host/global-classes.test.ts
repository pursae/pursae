/**
 * Global classes (patch 0049): the class stylesheet, the editor canvas's rules, data-wb-cls in the
 * published markup, the reducer's class actions, copy / delete paths carrying `cls`, and the host's
 * controller (withoutClasses, PUT only on a change).
 */
import { describe, expect, it, vi } from 'vitest'
import { blankDoc, cloneSection, createSection } from '@/builder/data'
import { renderStatic } from '@/builder/live/renderStatic'
import { CLASS_ID_RE, classesCSS, clsIds, newClassId, sectionClassCSS, type LocalStyles } from '@/builder/localStyles'
import { historyReducer, initHistory, type DocAction } from '@/builder/store'
import type { DocState, Section } from '@/builder/types'
import { BASE_KEY, ClassesController, rebaseClasses, stableJson, withoutClasses } from '../../host/classes'

const run = (doc: DocState, a: DocAction) => {
  const h = historyReducer(initHistory(doc), a)
  return h.entries[h.cursor].doc
}

const classes: LocalStyles = {
  c_btn01: { label: 'Button', v: [{ bp: '', st: '', p: { 'border-radius': '99px' } }, { bp: '', st: 'hover', p: { color: 'red' } }] },
  c_big01: { label: 'Big', v: [{ bp: 'mobile', st: '', p: { 'font-size': '40px' } }] },
}

function hero(): { doc: DocState; s: Section } {
  const s = createSection('hero')
  s.cls = { title: ['c_big01', 'c_btn01', 'c_btn01', 'bad id'] }
  return { doc: { ...blankDoc(), sections: [s], wbClasses: classes }, s }
}

describe('global classes: CSS', () => {
  it('prints the site stylesheet like local styles, against data-wb-cls', () => {
    expect(classesCSS(classes)).toBe(
      '[data-wb-cls~="c_btn01"]:not(#_):not(#_){border-radius:99px !important}\n' +
        '[data-wb-cls~="c_btn01"]:not(#_):not(#_):hover{color:red !important}\n' +
        '@container (max-width:639px){\n[data-wb-cls~="c_big01"]:not(#_):not(#_){font-size:40px !important}\n}\n',
    )
    expect(classesCSS(undefined)).toBe('')
    expect(classesCSS({ 'not-a-class': { label: 'x', v: [{ bp: '', st: '', p: { color: 'red' } }] } })).toBe('')
  })

  it('ids are valid, unique, byte-ordered', () => {
    expect(clsIds(['c_zz000', 'c_aa000', 'c_zz000', 'x'])).toEqual(['c_aa000', 'c_zz000'])
    expect(CLASS_ID_RE.test(newClassId(classes))).toBe(true)
  })

  it('the canvas merges an element’s classes in id order against data-el', () => {
    const { s } = hero()
    const css = sectionClassCSS(s, classes, 'data-el')
    expect(css).toContain(`[data-el="${s.id}:title"]:not(#_):not(#_){border-radius:99px !important}`)
    expect(css).toContain(`@container (max-width:639px){\n[data-el="${s.id}:title"]:not(#_):not(#_){font-size:40px !important}`)
    expect(sectionClassCSS({ ...s, kind: 'code' }, classes, 'data-el')).toBe('')
    expect(sectionClassCSS(s, undefined, 'data-el')).toBe('')
  })
})

describe('global classes: published markup', () => {
  it('prints data-wb-cls on the element and nothing else of the classes', () => {
    const { doc, s } = hero()
    const out = renderStatic(doc, { postId: 7, formAction: (id: string) => `https://x.test/form/${id}`, siteUrl: 'https://x.test' })
    expect(out.html).toContain('data-wb-cls="c_big01 c_btn01"')
    expect(out.html).not.toContain('bad id')
    expect(out.css).not.toContain('data-wb-cls')
    // Without classes the markup is what it was.
    const plain = renderStatic({ ...doc, sections: [{ ...s, cls: undefined }] }, { postId: 7, formAction: (id: string) => `https://x.test/form/${id}`, siteUrl: 'https://x.test' })
    expect(plain.html).not.toContain('data-wb-cls')
  })
})

describe('global classes: reducer', () => {
  it('applies and removes classes of an element', () => {
    const { doc, s } = hero()
    let d = run(doc, { type: 'cls', id: s.id, el: 'subtitle', ids: ['c_btn01'], label: 'Class added' })
    expect(d.sections[0].cls?.subtitle).toEqual(['c_btn01'])
    d = run(d, { type: 'cls', id: s.id, el: 'subtitle', ids: [], label: 'Class removed' })
    expect(d.sections[0].cls?.subtitle).toBeUndefined()
  })

  it('creates a class from the element’s own styles, renames, edits and deletes it', () => {
    const { doc, s } = hero()
    s.local = { subtitle: { v: [{ bp: '', st: '', p: { color: 'blue' } }] } }
    let d = run(doc, { type: 'classCreate', id: s.id, el: 'subtitle', cid: 'c_new001', label: 'Lead', fromOwn: true })
    expect(d.wbClasses?.c_new001).toEqual({ label: 'Lead', v: [{ bp: '', st: '', p: { color: 'blue' } }] })
    expect(d.sections[0].local?.subtitle).toBeUndefined()
    expect(d.sections[0].cls?.subtitle).toEqual(['c_new001'])
    d = run(d, { type: 'classRename', cid: 'c_new001', label: '  Lead text ' })
    expect(d.wbClasses?.c_new001.label).toBe('Lead text')
    d = run(d, { type: 'classDecls', cid: 'c_new001', bp: 'tablet', st: '', decls: { color: 'green' } })
    expect(d.wbClasses?.c_new001.v).toContainEqual({ bp: 'tablet', st: '', p: { color: 'green' } })
    d = run(d, { type: 'classDecls', cid: 'c_new001', bp: '', st: '', decls: { color: null } })
    d = run(d, { type: 'classDecls', cid: 'c_new001', bp: 'tablet', st: '', decls: { color: null } })
    // A class keeps its name with no declarations.
    expect(d.wbClasses?.c_new001).toEqual({ label: 'Lead text', v: [] })
    d = run(d, { type: 'classDelete', cid: 'c_new001' })
    expect(d.wbClasses?.c_new001).toBeUndefined()
    expect(d.sections[0].cls?.subtitle).toBeUndefined()
    expect(d.sections[0].cls?.title).toEqual(['c_big01', 'c_btn01', 'c_btn01', 'bad id'])
    // The last class gone: an empty working copy, not none (the host saves a defined one).
    d = run(d, { type: 'classes', classes: undefined, label: 'x' })
    expect(d.wbClasses).toEqual({})
  })

  it('a section copy carries cls onto the new item ids', () => {
    const s = createSection('features')
    const item = s.items[0].id
    s.cls = { title: ['c_btn01'], [`items.${item}.title`]: ['c_big01'] }
    const c = cloneSection(s)
    expect(c.cls?.title).toEqual(['c_btn01'])
    const moved = Object.keys(c.cls ?? {}).find((k) => k.startsWith('items.'))
    expect(moved).toBe(`items.${c.items[0].id}.title`)
    expect(c.cls).not.toBe(s.cls)
  })
})

describe('global classes: host', () => {
  it('withoutClasses drops the working copy only', () => {
    const { doc } = hero()
    expect('wbClasses' in withoutClasses(doc)).toBe(false)
    const bare = { ...doc }
    delete bare.wbClasses
    expect(withoutClasses(bare)).toBe(bare)
  })

  it('saves on publish only when the working copy changed, and only when editable', async () => {
    const request = vi.fn(async (_m: string, _r: string, o?: { json?: unknown }) => ({ data: (o?.json ?? {}) as { classes: LocalStyles }, status: 200, headers: new Headers() }))
    const notify = vi.fn()
    const c = new ClassesController({ rest: { request } as never, notify, editable: true, initial: classes })
    const { doc } = hero()
    await c.publish({ ...doc, wbClasses: undefined })
    await c.publish({ ...doc, wbClasses: JSON.parse(JSON.stringify(classes)) })
    expect(request).not.toHaveBeenCalled()
    const next = { ...classes, c_new001: { label: 'New', v: [] } }
    await c.publish({ ...doc, wbClasses: next })
    expect(request).toHaveBeenCalledWith('PUT', 'web-builder/v2/classes', { json: { classes: next, base: classes } })
    await c.publish({ ...doc, wbClasses: next })
    expect(request).toHaveBeenCalledTimes(1)
    // The next save starts from what was sent, not from an answer holding another editor's classes.
    await c.publish({ ...doc, wbClasses: {} })
    expect(request).toHaveBeenLastCalledWith('PUT', 'web-builder/v2/classes', { json: { classes: {}, base: next } })
    request.mockClear()
    const ro = new ClassesController({ rest: { request } as never, notify, editable: false, initial: classes })
    await ro.publish({ ...doc, wbClasses: next })
    expect(request).not.toHaveBeenCalled()
    expect(stableJson({ b: 1, a: [2, { d: 1, c: 2 }] })).toBe('{"a":[2,{"c":2,"d":1}],"b":1}')
  })
})

describe('global classes: unpublished edits are kept in the draft (scan 2026-12-17)', () => {
  const request = vi.fn()
  const ctl = () => new ClassesController({ rest: { request } as never, notify: vi.fn(), editable: true, initial: classes })

  it('the autosaved doc carries the working copy and its base while it differs', () => {
    const c = ctl()
    const { doc } = hero()
    // Unchanged: nothing extra in the draft.
    expect('wbClasses' in c.forDraft(doc)).toBe(false)
    // "Class from these styles": the element's own styles moved into a new class.
    const moved = run(doc, { type: 'classCreate', id: doc.sections[0].id, el: 'title', cid: 'c_abcd12', label: 'Mine', fromOwn: true } as DocAction)
    const draft = c.forDraft(moved) as DocState & { [BASE_KEY]?: LocalStyles }
    expect(draft.wbClasses?.c_abcd12).toBeTruthy()
    expect(draft[BASE_KEY]).toEqual(classes)
    // Never published with the page.
    expect(BASE_KEY in withoutClasses(draft)).toBe(false)
    expect('wbClasses' in withoutClasses(draft)).toBe(false)
    // Read-only: never.
    const ro = new ClassesController({ rest: { request } as never, notify: vi.fn(), editable: false, initial: classes })
    expect('wbClasses' in ro.forDraft(moved)).toBe(false)
  })

  it('a restored draft keeps its class edits, rebased on the classes stored now', () => {
    const mine: LocalStyles = { c_btn01: { label: 'Button', v: [{ bp: '', st: '', p: { color: 'blue' } }] }, c_mine01: { label: 'Mine', v: [] } } // c_big01 deleted
    const current: LocalStyles = { ...classes, c_other1: { label: 'Other', v: [] } }
    const c = new ClassesController({ rest: { request } as never, notify: vi.fn(), editable: true, initial: current })
    const { doc } = hero()
    const restored = c.restore({ ...doc, wbClasses: mine, [BASE_KEY]: classes } as DocState)
    expect(Object.keys(restored.wbClasses ?? {}).sort()).toEqual(['c_btn01', 'c_mine01', 'c_other1'])
    expect(restored.wbClasses?.c_btn01).toEqual(mine.c_btn01)
    expect(BASE_KEY in restored).toBe(false)
    // A published doc (no base) opens without a working copy.
    expect('wbClasses' in c.restore(doc)).toBe(false)
    expect(rebaseClasses({}, {}, current)).toEqual(current)
  })
})
