import { findSection, isSlot } from './data'
import { navId } from './navTree'
import { deleteSelection, duplicateSelection, isElHidden, parentSelection, toggleHideSelection, type SelCtx } from './selectionActions'
import { historyReducer, initHistory, type DocAction } from './store'
import type { DocState, Selection } from './types'

/** Several layers selected at once (patch 0051): which ones, and delete / duplicate / hide for all of them. */

export const pickKey = (s: Selection) => navId(s.sectionId, s.el)
const same = (a: Selection, b: Selection) => pickKey(a) === pickKey(b)

/** Select all: every section of the page (what is inside them comes with them). */
export const allPicks = (doc: Pick<DocState, 'sections'>): Selection[] => doc.sections.filter((s) => !isSlot(s.kind)).map((s) => ({ sectionId: s.id }))

export const togglePick = (picks: Selection[], sel: Selection): Selection[] => (picks.some((p) => same(p, sel)) ? picks.filter((p) => !same(p, sel)) : [...picks, sel])

/** The rows from anchor to sel in the order they are listed. */
export function rangePicks(order: Selection[], anchor: Selection | null, sel: Selection): Selection[] {
  const a = anchor ? order.findIndex((o) => same(o, anchor)) : -1
  const b = order.findIndex((o) => same(o, sel))
  if (a < 0 || b < 0) return [sel]
  return order.slice(Math.min(a, b), Math.max(a, b) + 1)
}

/** Picks that still exist in the doc. */
export function livePicks(doc: Pick<DocState, 'sections'>, picks: Selection[]): Selection[] {
  const live = picks.filter((p) => {
    const s = findSection(doc, p.sectionId)
    return !!s && (!p.el?.startsWith('items.') || s.items.some((i) => i.id === p.el!.split('.')[1]))
  })
  return live.length === picks.length ? picks : live
}

/** Without the picks inside another pick: an action on the outer one covers them. */
export function outerPicks(doc: Pick<DocState, 'sections'>, picks: Selection[]): Selection[] {
  const keys = new Set(picks.map(pickKey))
  return picks.filter((p) => {
    for (let up = parentSelection(doc, p); up; up = parentSelection(doc, up)) if (keys.has(pickKey(up))) return false
    return true
  })
}

const isHidden = (doc: Pick<DocState, 'sections'>, p: Selection) => {
  const s = findSection(doc, p.sectionId)
  return !!s && (p.el ? isElHidden(s, p.el) : s.hidden)
}
export const allHidden = (doc: Pick<DocState, 'sections'>, picks: Selection[]) => picks.length > 0 && picks.every((p) => isHidden(doc, p))

export interface PicksResult {
  doc: DocState
  /** How many layers changed. */
  done: number
  /** Why some did not (the single-layer action's own message). */
  note?: string
}

/** Runs the single-layer action on each pick over one working copy, so the page changes in one undo step. */
export function runPicks(doc: DocState, picks: Selection[], op: 'delete' | 'duplicate' | 'hide'): PicksResult {
  let cur = doc
  let done = 0
  let note: string | undefined
  let said: string | undefined
  const step = (a: DocAction) => {
    const h = historyReducer(initHistory(cur), a)
    cur = h.entries[h.cursor].doc
  }
  const show = op === 'hide' && allHidden(doc, picks)
  for (const p of outerPicks(doc, picks)) {
    const before = cur
    said = undefined
    const ctx: SelCtx = { doc: cur, dispatch: step, select: () => {}, notify: (m) => (said = m), remove: (id) => step({ type: 'remove', id }) }
    if (op === 'delete') deleteSelection(ctx, p)
    else if (op === 'duplicate') duplicateSelection(ctx, p)
    else if (isHidden(cur, p) === show) toggleHideSelection(ctx, p)
    if (cur !== before) done++
    else note = said ?? note
  }
  return { doc: cur, done, note }
}
