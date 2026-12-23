/**
 * What a click on an entry of the widget panel (or the command search) adds, and where: a single
 * element goes into the selected cell, a form field into the selected custom form; everything else is a
 * section of its own.
 */
import { cloneSection, createLayout, createSection, defaultBox, locate, nestHeight, uid, CELL_DEFAULTS, MAX_CELLS, MAX_DEPTH } from './data'
import { dynDefaults, isDynWidget } from './dynamic/model'
import { mapSection } from './store'
import type { DocState, Item, Payload, PaletteId, Section, Selection } from './types'
import { applyVariant } from './variants'
import { FORM_FIELD_LIMITS, newFormField, parseFormFields, stringifyFormFields } from './variants/form-fields'

const CUSTOM_FORM = 'custom'

/** The section `p` adds. nested: it fills a container cell, without room of its own. */
export function sectionFor(p: Payload, nested?: { palette: PaletteId }): Section {
  if (p.section) return cloneSection(p.section)
  const content = p.field ? { ...p.content, formFields: stringifyFormFields([newFormField(p.field, [])]) } : p.content
  let s = createSection(p.kind, content)
  if (nested && p.kind === 'layout') {
    const l = createLayout(content?.type === 'grid' ? 'grid' : 'flex', content?.structure ?? 'col', { nested: true, palette: nested.palette })
    s = { ...l, content: { ...l.content, ...content } }
  }
  if (p.items) s = { ...s, items: p.items.map((it, i) => ({ ...s.items[i % Math.max(1, s.items.length)], ...it, id: uid('i') })) }
  // A divider or a pricing table is called that in the structure list, not "Announcement bar" or "Cards".
  if (p.variant) s = { ...applyVariant(s, p.variant), name: p.field ? s.name : p.label }
  if (p.cell && s.kind === 'layout' && s.items[0]) s = { ...s, items: [{ ...s.items[0], ...cellContent(p) }, ...s.items.slice(1)] }
  return s
}

/** The type and first content of a cell that holds `p`. */
export function cellContent(p: Payload): Pick<Item, 'title' | 'text' | 'dyn' | 'sub'> {
  const cell = p.cell ?? ''
  return { title: cell, text: CELL_DEFAULTS[cell], ...(isDynWidget(cell) ? { dyn: p.dyn ?? dynDefaults(cell) } : {}) }
}

/** The container cell the selection is in: the cell itself, or the one that holds the selected section. */
export function selectedCell(doc: DocState, sel: Selection | null): { s: Section; item: Item; depth: number } | null {
  const loc = locate(doc.sections, sel?.sectionId)
  if (!loc) return null
  if (loc.s.kind === 'layout') {
    const item = loc.s.items.find((i) => sel?.el?.startsWith(`items.${i.id}.`)) ?? (sel?.el ? undefined : loc.s.items.find((i) => !i.title))
    return item ? { s: loc.s, item, depth: loc.depth } : null
  }
  return loc.parent?.kind === 'layout' && loc.item ? { s: loc.parent, item: loc.item, depth: loc.depth - 1 } : null
}

/** One change of the document and what is selected after it. */
export interface Placed {
  doc: DocState
  select: Selection
}

/**
 * `p` put where the selection is: null when it makes a section of its own (nothing fitting is selected,
 * the container is full or too deep).
 */
export function placeInSelection(doc: DocState, sel: Selection | null, p: Payload): Placed | null {
  if (p.section) return null
  if (p.field) {
    const s = locate(doc.sections, sel?.sectionId)?.s
    if (s?.kind !== 'form' || s.content.variant !== CUSTOM_FORM) return null
    const list = parseFormFields(s.content.formFields)
    if (list.length >= FORM_FIELD_LIMITS.fields) return null
    const formFields = stringifyFormFields([...list, newFormField(p.field, list)])
    return { doc: mapSection(doc, s.id, (x) => ({ ...x, content: { ...x.content, formFields } })), select: { sectionId: s.id } }
  }
  if (!p.cell && !p.nest) return null
  const at = selectedCell(doc, sel)
  if (!at) return null
  const sub = p.cell ? undefined : sectionFor(p, { palette: at.s.style.palette })
  if (sub && at.depth + nestHeight(sub) > MAX_DEPTH) return null
  const fill = sub ? { title: 'layout', text: '', sub } : cellContent(p)
  // A filled cell keeps what it has; the new one comes right after it.
  const empty = !at.item.title || (at.item.title === 'layout' && !at.item.sub)
  if (!empty && at.s.items.length >= MAX_CELLS) return null
  const id = empty ? at.item.id : uid('c')
  const next = mapSection(doc, at.s.id, (x) => {
    if (empty) return { ...x, items: x.items.map((i) => (i.id === id ? { ...i, ...fill } : i)) }
    const items = x.items.flatMap((i) => (i.id === at.item.id ? [i, { id, ...fill } as Item] : [i]))
    if (x.content.type !== 'grid') return { ...x, items }
    const box = { ...defaultBox(x), ...x.box }
    return { ...x, items, box: { ...box, gridRows: Math.max(box.gridRows, Math.ceil(items.length / Math.max(1, box.gridCols))) } }
  })
  return { doc: next, select: sub ? { sectionId: sub.id } : { sectionId: at.s.id, el: `items.${id}.text` } }
}
