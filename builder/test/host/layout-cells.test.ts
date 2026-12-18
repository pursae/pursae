/**
 * Layout cells after the scan of 2026-12-17 (patch 0054): duplicating a dynamic cell keeps its
 * settings; the grid size slider does not empty the cells it passes over.
 */
import { describe, expect, it } from 'vitest'
import { blankDoc, createLayout } from '@/builder/data'
import { duplicateSelection, type SelCtx } from '@/builder/selectionActions'
import { historyReducer, initHistory, type DocAction, type HistoryState } from '@/builder/store'
import type { DocState } from '@/builder/types'

const run = (h: HistoryState, a: DocAction) => historyReducer(h, a)

describe('layout cells', () => {
  it('a duplicated dynamic cell keeps its settings', () => {
    const s = createLayout('grid', 'g2x2')
    s.items[0] = { ...s.items[0], title: 'products', dyn: { size: 'large', ratio: 1.5, fields: ['date'] } }
    let cur: DocState = { ...blankDoc(), sections: [s] }
    const c = {
      doc: cur,
      dispatch: (a: unknown) => {
        const h = historyReducer(initHistory(cur), a as DocAction)
        cur = h.entries[h.cursor].doc
      },
      select: () => {},
      notify: () => {},
      remove: () => {},
    } as unknown as SelCtx
    expect(duplicateSelection(c, { sectionId: s.id, el: `items.${s.items[0].id}.text` })).toBe(true)
    const copy = cur.sections[0].items[1]
    expect(copy.title).toBe('products')
    expect(copy.dyn).toEqual({ size: 'large', ratio: 1.5, fields: ['date'] })
    expect(copy.dyn).not.toBe(s.items[0].dyn)
  })

  it('the grid size slider does not empty cells it passes over in one drag', () => {
    const s = createLayout('grid', 'g2x2')
    s.items = s.items.map((it, i) => ({ ...it, title: 'text', text: `Text ${i}` }))
    let h = initHistory({ ...blankDoc(), sections: [s] })
    h = run(h, { type: 'gridSize', id: s.id, cols: 1, rows: 2 })
    expect(h.entries[h.cursor].doc.sections[0].items).toHaveLength(2)
    h = run(h, { type: 'gridSize', id: s.id, cols: 2, rows: 2 })
    expect(h.entries[h.cursor].doc.sections[0].items.map((i) => i.text)).toEqual(['Text 0', 'Text 1', 'Text 2', 'Text 3'])
    // One history entry for the drag; undo goes back to before it.
    h = run(h, { type: 'undo' })
    expect(h.entries[h.cursor].doc.sections[0].items).toHaveLength(4)
  })
})
