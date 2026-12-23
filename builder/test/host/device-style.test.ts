/** The Style tab in the tablet and phone view (deviceStyle.ts): what a change writes, and what the controls show. */
import { describe, expect, it } from 'vitest'
import { blankDoc, createSection } from '@/builder/data'
import { clearOwn, esAt, ownKeys } from '@/builder/deviceStyle'
import { nativeLocalCSS, type Device } from '@/builder/localStyles'
import { historyReducer, initHistory, type HistoryState } from '@/builder/store'
import type { ElStyle, Section } from '@/builder/types'

function page(kind: Section['kind'] = 'hero') {
  const s = createSection(kind)
  let h: HistoryState = initHistory({ ...blankDoc(), sections: [s] })
  return {
    id: s.id,
    get s() {
      return h.entries[h.cursor].doc.sections[0]
    },
    get steps() {
      return h.cursor
    },
    set(el: string, bp: Device | undefined, patch: Partial<ElStyle> | null, key?: string) {
      h = historyReducer(h, { type: 'elStyle', id: s.id, el, patch, bp, key })
    },
    undo() {
      h = historyReducer(h, { type: 'undo' })
    },
  }
}

describe('style per device', () => {
  it('writes a phone change to the phone only', () => {
    const p = page()
    p.set('title', '', { fontSize: 28 })
    p.set('title', 'mobile', { fontSize: 22 })
    expect(p.s.els?.title.fontSize).toBe(28)
    expect(p.s.local?.title.v).toEqual([{ bp: 'mobile', st: '', p: { 'font-size': '22px' } }])
    expect(esAt(p.s, 'title', '', 'heading').fontSize).toBe(28)
    expect(esAt(p.s, 'title', 'tablet', 'heading').fontSize).toBe(28)
    expect(esAt(p.s, 'title', 'mobile', 'heading').fontSize).toBe(22)
    expect([...ownKeys(p.s.local, 'title', 'mobile', 'heading')]).toEqual(['fontSize'])
    expect(nativeLocalCSS(p.s, 'data-wb-el')).toMatch(/@container \(max-width:\d+px\)\{\n[^{]*\{font-size:22px !important\}/)
  })

  it('a tablet value reaches the phone until the phone has its own', () => {
    const p = page()
    p.set('title', 'tablet', { color: '#ff0000' })
    expect(esAt(p.s, 'title', 'mobile', 'heading').color).toBe('#ff0000')
    expect(ownKeys(p.s.local, 'title', 'mobile', 'heading').size).toBe(0)
    p.set('title', 'mobile', { color: '#00ff00' })
    expect(esAt(p.s, 'title', 'tablet', 'heading').color).toBe('#ff0000')
    // Back to the wider device's.
    p.set('title', 'mobile', { color: undefined })
    expect(esAt(p.s, 'title', 'mobile', 'heading').color).toBe('#ff0000')
    expect(p.s.els?.title).toBeUndefined()
  })

  it('a large size set on the desktop shrinks on narrow screens, a small one stays', () => {
    const p = page()
    p.set('title', '', { fontSize: 90 }, 'fs')
    expect(p.s.local?.title.v).toEqual([{ bp: 'tablet', st: '', p: { 'font-size': 'clamp(30px, 7.50cqi, 90px)' } }])
    expect(esAt(p.s, 'title', 'mobile', 'heading').fontSize).toBe(30)
    expect(ownKeys(p.s.local, 'title', 'tablet', 'heading').size).toBe(0) // not the author's choice
    p.set('title', '', { fontSize: 24 }, 'fs')
    expect(p.s.local).toBeUndefined()
    p.set('title', '', { fontSize: 90 }, 'fs')
    p.set('title', '', null)
    expect(p.s.els?.title).toBeUndefined()
    expect(p.s.local).toBeUndefined()
  })

  it('leaves a size the author gave the tablet alone', () => {
    const p = page()
    p.set('title', 'tablet', { fontSize: 60 })
    p.set('title', '', { fontSize: 90 })
    expect(p.s.local?.title.v).toEqual([{ bp: 'tablet', st: '', p: { 'font-size': '60px' } }])
  })

  it('a change without a device view is stored as before', () => {
    const p = page()
    p.set('title', undefined, { fontSize: 90 })
    expect(p.s.els?.title).toEqual({ fontSize: 90 })
    expect(p.s.local).toBeUndefined()
  })

  it('spacing: the sides a device does not change stay the desktop’s', () => {
    const p = page()
    p.set('title', '', { margin: { t: 10, r: 0, b: 40, l: 0 } })
    p.set('title', 'mobile', { mb: 12 })
    expect(p.s.local?.title.v[0].p).toEqual({ margin: '10px 0px 12px 0px' })
    expect(esAt(p.s, 'title', 'mobile', 'heading').margin).toEqual({ t: 10, r: 0, b: 12, l: 0 })
    p.set('title', 'mobile', { padding: { t: 4, r: 4, b: 4, l: 4 } })
    expect(esAt(p.s, 'title', 'mobile', 'heading').padding).toEqual({ t: 4, r: 4, b: 4, l: 4 })
    expect(p.s.els?.title.padding).toBeUndefined()
  })

  it('auto width on the phone where the desktop has a width', () => {
    const p = page()
    p.set('title', '', { width: 640, widthUnit: 'px' })
    p.set('title', 'mobile', { width: 100, widthUnit: '%' })
    expect(esAt(p.s, 'title', 'mobile', 'heading')).toMatchObject({ width: 100, widthUnit: '%' })
    p.set('title', 'mobile', { width: undefined, widthUnit: undefined })
    expect(p.s.local?.title.v[0].p.width).toBe('auto')
    expect(esAt(p.s, 'title', 'mobile', 'heading').width).toBeUndefined()
    expect(esAt(p.s, 'title', '', 'heading').width).toBe(640)
    // The mark's click takes the phone's own width away.
    expect(clearOwn(p.s.local, 'title', 'mobile', 'heading', ['width'])).toHaveProperty('width', null)
  })

  it('settings with one value stay shared: font family, icons', () => {
    const p = page('features')
    p.set('title', 'mobile', { font: 'Inter', fontWeight: 600 })
    expect(p.s.els?.title).toMatchObject({ font: 'Inter', fontWeight: 600 })
    const icon = `items.${p.s.items[0].id}.icon`
    p.set(icon, 'mobile', { iconSize: 40, bg: '#112233' })
    expect(p.s.els?.[icon]).toEqual({ iconSize: 40, bg: '#112233' })
    expect(p.s.local).toBeUndefined()
  })

  it('cards: border, shadow and corners per device; reset removes that device only', () => {
    const p = page('features')
    const card = `items.${p.s.items[0].id}.card`
    p.set(card, '', { bg: '#ffffff' })
    p.set(card, 'tablet', { radius: 24 })
    p.set(card, 'mobile', { border: '2px solid #000000', shadow: 'none', radius: 0 })
    expect(p.s.els?.[card]).toEqual({ bg: '#ffffff' })
    expect(p.s.local?.[card].v.find((v) => v.bp === 'mobile')?.p).toEqual({ border: '2px solid #000000', 'box-shadow': 'none', 'border-radius': '0px' })
    p.set(card, 'mobile', null)
    expect(p.s.local?.[card].v).toEqual([{ bp: 'tablet', st: '', p: { 'border-radius': '24px' } }])
    expect(p.s.els?.[card]).toEqual({ bg: '#ffffff' })
  })

  it('one undo takes a change back, both parts of it', () => {
    const p = page()
    p.set('title', '', { fontSize: 90 }, 'fs')
    p.set('title', '', { fontSize: 100 }, 'fs')
    expect(p.steps).toBe(1)
    p.undo()
    expect(p.s.local).toBeUndefined()
    expect(p.s.els?.title?.fontSize).toBeUndefined()
  })

  it('a phone view keeps what the controls cannot show', () => {
    const p = page()
    p.set('title', 'mobile', { fontSize: 22 })
    const own = p.s.local!.title.v[0].p
    own.filter = 'blur(1px)'
    p.set('title', 'mobile', null)
    expect(p.s.local?.title.v[0].p).toEqual({ filter: 'blur(1px)' })
  })
})
