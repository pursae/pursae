import { createContext, useContext } from 'react'
import { CELL_DEFAULTS, KINDS, MAX_CELLS, MAX_DEPTH, isPinned, isSlot, cloneSection, createLayout, defaultBox, fieldKind, findSection, getValue, fieldLabel, isCardEl, locate, nestHeight, newItem, resizeCells, uid } from './data'
import type { BgSettings, CellBox, CellType, ContainerBox, Device, ElStyle, GridSettings, Item, PageSettings, SavedComponent, DocState, LayoutType, Mode, Payload, Section, SectionStyle, Selection, SiteSettings } from './types'
import { t } from './i18n'
import { setDecls, variantOf, type Device as LocalDevice, type LocalEntry, type LocalStyles, type State as LocalState } from './localStyles'
import { applyDecls, clearOwn, deviceChange, isFluid } from './deviceStyle'
import { docClasses } from './host'
import { dynDefaults, isDynWidget } from './dynamic/model'
import type { DynSettings } from './types'
import type { CanvasView } from './view'
export type DocAction =
  // session: the writes of one typing session on the canvas are one history entry.
  | { type: 'field'; id: string; el: string; value: string; session?: string }
  | { type: 'content'; id: string; key: string; value: string; label: string }
  | { type: 'rename'; id: string; name: string }
  | { type: 'style'; id: string; patch: Partial<SectionStyle>; label?: string; key?: string }
  | { type: 'cell'; id: string; itemId: string; cell: CellType; dyn?: DynSettings }
  | { type: 'nest'; id: string; itemId: string; section: Section }
  | { type: 'structure'; id: string; structure: string }
  | { type: 'box'; id: string; patch: Partial<ContainerBox>; key?: string }
  | { type: 'cellBox'; id: string; itemId: string; patch: Partial<CellBox>; key?: string }
  | { type: 'gridSize'; id: string; cols: number; rows: number }
  /** Containers take any number of children (patch 0026): a new cell, optionally holding `cell`, after `after` (else last). */
  | { type: 'appendCell'; id: string; cell?: CellType; after?: string; dyn?: DynSettings }
  // bp: the device view the change was made in (deviceStyle.ts); without it the patch goes to the settings as it is.
  | { type: 'elStyle'; id: string; el: string; patch: Partial<ElStyle> | null; key?: string; bp?: LocalDevice }
  | { type: 'addItem'; id: string; item?: Item }
  | { type: 'removeItem'; id: string; itemId: string }
  | { type: 'move'; id: string; dir: -1 | 1 }
  | { type: 'reorder'; ids: string[] }
  | { type: 'toggleHidden'; id: string }
  | { type: 'remove'; id: string }
  | { type: 'duplicate'; id: string }
  | { type: 'insert'; section: Section; index: number }
  | { type: 'site'; patch: Partial<SiteSettings>; key?: string }
  | { type: 'grid'; id: string; patch: Partial<GridSettings>; key?: string }
  | { type: 'bg'; id: string; patch: Partial<BgSettings>; key?: string; label?: string }
  | { type: 'itemPatch'; id: string; itemId: string; patch: Partial<Item> }
  /** Theme Builder: settings of a dynamic widget cell. */
  | { type: 'dyn'; id: string; itemId: string; patch: Partial<DynSettings>; key?: string }
  | { type: 'setElStyle'; id: string; el: string; style: ElStyle }
  /** Local styles (patch 0044): set (value) or remove (null) declarations of one element × device × state. */
  | { type: 'local'; id: string; el: string; bp: LocalDevice; st: LocalState; decls: Record<string, string | null>; key?: string }
  /** Local styles: one element's whole entry (paste) or none (reset). */
  | { type: 'localEntry'; id: string; el: string; entry: LocalEntry | null }
  /** Global classes (patch 0049): an element's class ids; the site's classes (DocState.wbClasses). */
  | { type: 'cls'; id: string; el: string; ids: string[]; label: string }
  | { type: 'classes'; classes: LocalStyles | undefined; label: string }
  | { type: 'classDecls'; cid: string; bp: LocalDevice; st: LocalState; decls: Record<string, string | null>; key?: string }
  /** A new class applied to an element; fromOwn moves the element's own local styles into it. */
  | { type: 'classCreate'; id: string; el: string; cid: string; label: string; fromOwn: boolean }
  | { type: 'classRename'; cid: string; label: string }
  /** Deletes a class from the site and from every element of this page. */
  | { type: 'classDelete'; cid: string }
  /** A whole new document; `key` (a host field's typing session) merges consecutive edits into one entry, however slowly typed. */
  | { type: 'replace'; doc: DocState; label: string; key?: string }
  | { type: 'jump'; cursor: number }
  | { type: 'undo' }
  | { type: 'redo' }

export interface HistoryState {
  entries: { doc: DocState; label: string; at: number }[]
  cursor: number
  lastKey?: string
  lastAt: number
  sv: number // structure version, drives layout animations
  rev: number
}

export const initHistory = (doc: DocState): HistoryState => ({
  entries: [{ doc, label: t('Page opened'), at: Date.now() }],
  cursor: 0,
  lastAt: 0,
  sv: 0,
  rev: 0,
})

/** Maps the section with `id` wherever it lives (top level or nested in layout cells); null when absent. */
function mapIn(list: Section[], id: string, fn: (s: Section) => Section): Section[] | null {
  let hit = false
  const out = list.map((s) => {
    if (hit) return s
    if (s.id === id) {
      hit = true
      return fn(s)
    }
    if (!s.items.some((i) => i.sub)) return s
    const items = s.items.map((i) => {
      if (hit || !i.sub) return i
      const r = mapIn([i.sub], id, fn)
      if (!r) return i
      hit = true
      return { ...i, sub: r[0] }
    })
    return hit ? { ...s, items } : s
  })
  return hit ? out : null
}

export const mapSection = (doc: DocState, id: string, fn: (s: Section) => Section): DocState => {
  const sections = mapIn(doc.sections, id, fn)
  return sections ? { ...doc, sections } : doc
}

const emptyCell = (i: Item): Item => ({ ...i, title: '', text: '', sub: undefined, dyn: undefined })

/** Allowed index range: nav stays first and footer stays last. */
export function insertBounds(sections: Section[]) {
  const min = sections[0] && isPinned(sections[0].kind) ? 1 : 0
  const last = sections[sections.length - 1]
  const max = last && isPinned(last.kind) && sections.length > min ? sections.length - 1 : sections.length
  return { min, max }
}

function apply(doc: DocState, a: DocAction): { doc: DocState; label: string; key?: string; structural?: boolean } | null {
  switch (a.type) {
    case 'field': {
      const s = findSection(doc, a.id)
      if (!s || getValue(s, a.el) === a.value || isCardEl(a.el)) return null
      const next = mapSection(doc, a.id, (sec) => {
        if (a.el.startsWith('items.')) {
          const [, itemId, f] = a.el.split('.')
          return { ...sec, items: sec.items.map((i) => (i.id === itemId ? { ...i, [f === 'text' ? 'text' : f === 'icon' ? 'icon' : f === 'image' ? 'image' : 'title']: a.value } : i)) }
        }
        return { ...sec, content: { ...sec.content, [a.el]: a.value } }
      })
      return { doc: next, label: t('{v} edited', { v: fieldLabel(s, a.el) }), key: a.session ? `field:${a.session}` : `f:${a.id}:${a.el}` }
    }
    case 'content':
      return { doc: mapSection(doc, a.id, (s) => ({ ...s, content: { ...s.content, [a.key]: a.value } })), label: a.label, key: `c:${a.id}:${a.key}` }
    case 'rename':
      return { doc: mapSection(doc, a.id, (s) => ({ ...s, name: a.name })), label: t('Section name changed'), key: `n:${a.id}` }
    case 'style':
      return {
        doc: mapSection(doc, a.id, (s) => ({ ...s, style: { ...s.style, ...a.patch } })),
        label: a.label ?? t('Style changed'),
        key: a.key ? `s:${a.id}:${a.key}` : undefined,
      }
    case 'cell': {
      if (a.cell === 'layout') {
        const loc = locate(doc.sections, a.id)
        if (!loc) return null
        return apply(doc, { type: 'nest', id: a.id, itemId: a.itemId, section: createLayout('flex', '50-50', { nested: true, palette: loc.s.style.palette }) })
      }
      return {
        doc: mapSection(doc, a.id, (s) => ({ ...s, items: s.items.map((i) => (i.id === a.itemId ? { ...emptyCell(i), title: a.cell, text: CELL_DEFAULTS[a.cell], ...(isDynWidget(a.cell) ? { dyn: a.dyn ?? dynDefaults(a.cell) } : {}) } : i)) })),
        label: a.cell ? t('Element added to cell') : t('Cell emptied'),
        structural: !!findSection(doc, a.id)?.items.find((i) => i.id === a.itemId)?.sub,
      }
    }
    case 'nest': {
      const loc = locate(doc.sections, a.id)
      if (!loc || loc.depth + nestHeight(a.section) > MAX_DEPTH || isSlot(a.section.kind)) return null
      return {
        doc: mapSection(doc, a.id, (s) => ({ ...s, items: s.items.map((i) => (i.id === a.itemId ? { ...i, title: 'layout', text: '', sub: a.section } : i)) })),
        label: a.section.kind === 'layout' ? t('{v} container added', { v: a.section.content.type === 'grid' ? 'Grid' : 'Flexbox' }) : t('{v} added to cell', { v: KINDS[a.section.kind].name }),
        structural: true,
      }
    }
    case 'structure':
      return {
        doc: mapSection(doc, a.id, (s) => {
          const content = { ...s.content, structure: a.structure }
          const d = defaultBox({ content, kind: s.kind })
          const box = s.box ? { ...s.box, gridCols: d.gridCols, gridRows: d.gridRows, direction: d.direction } : undefined
          return { ...s, content, box, items: resizeCells(s.items, a.structure).map((i) => (i.box?.width ? { ...i, box: { ...i.box, width: undefined } } : i)) }
        }),
        label: t('Structure changed'),
        structural: true,
      }
    case 'box':
      return {
        doc: mapSection(doc, a.id, (s) => ({ ...s, box: { ...defaultBox(s), ...s.box, ...a.patch } })),
        label: t('Container setting changed'),
        key: a.key ? `b:${a.id}:${a.key}` : undefined,
      }
    case 'elStyle':
      return {
        doc: mapSection(doc, a.id, (s) => {
          const els = { ...s.els }
          const kind = isCardEl(a.el) ? 'card' : fieldKind(s, a.el)
          if (a.patch === null) {
            // A device's own values, or (desktop) the settings with the size narrower screens got from them.
            if (a.bp) return { ...s, local: applyDecls(s.local, a.el, a.bp, clearOwn(s.local, a.el, a.bp, kind)) }
            // Where a link opens is not a look: it stays.
            if (els[a.el]?.blank) els[a.el] = { blank: true }
            else delete els[a.el]
            const auto = isFluid(variantOf(s.local, a.el, 'tablet', '')['font-size'])
            return { ...s, els, ...(auto && { local: applyDecls(s.local, a.el, 'tablet', { 'font-size': null }) }) }
          }
          if (a.bp === undefined) {
            els[a.el] = { ...els[a.el], ...a.patch }
            return { ...s, els }
          }
          const c = deviceChange(s, a.el, a.bp, kind, a.patch)
          if (Object.keys(c.patch).length) els[a.el] = { ...els[a.el], ...c.patch }
          return { ...s, ...(Object.keys(c.patch).length > 0 && { els }), ...(Object.keys(c.decls).length > 0 && { local: applyDecls(s.local, a.el, c.at, c.decls) }) }
        }),
        label: a.patch === null ? t('Element style reset') : a.bp ? t('Responsive style changed') : t('Element style changed'),
        key: a.key ? `e:${a.id}:${a.el}:${a.bp ?? ''}:${a.key}` : undefined,
      }
    case 'cellBox':
      return {
        doc: mapSection(doc, a.id, (s) => ({ ...s, items: s.items.map((i) => (i.id === a.itemId ? { ...i, box: { ...i.box, ...a.patch } } : i)) })),
        label: t('Cell setting changed'),
        key: a.key ? `cb:${a.itemId}:${a.key}` : undefined,
      }
    case 'appendCell': {
      const sec = findSection(doc, a.id)
      if (!sec || sec.kind !== 'layout' || sec.items.length >= MAX_CELLS) return null
      const cell: Item = { id: uid('c'), title: a.cell ?? '', text: a.cell ? CELL_DEFAULTS[a.cell] : '', ...(a.cell && isDynWidget(a.cell) ? { dyn: a.dyn ?? dynDefaults(a.cell) } : {}) }
      return {
        doc: mapSection(doc, a.id, (x) => {
          const i = a.after ? x.items.findIndex((it) => it.id === a.after) : -1
          const items = i < 0 ? [...x.items, cell] : [...x.items.slice(0, i + 1), cell, ...x.items.slice(i + 1)]
          if (x.content.type !== 'grid') return { ...x, items }
          const box = { ...defaultBox(x), ...x.box }
          return { ...x, items, box: { ...box, gridRows: Math.max(box.gridRows, Math.ceil(items.length / Math.max(1, box.gridCols))) } }
        }),
        label: a.cell ? t('Element added') : t('Cell added'),
        structural: true,
      }
    }
    case 'gridSize': {
      const n = Math.max(1, a.cols * a.rows)
      return {
        doc: mapSection(doc, a.id, (s) => ({
          ...s,
          box: { ...defaultBox(s), ...s.box, gridCols: a.cols, gridRows: a.rows },
          items: Array.from({ length: n }, (_, i) => s.items[i] ?? { id: uid('c'), title: '', text: '' }),
        })),
        label: t('Grid size changed'),
        key: `g:${a.id}`,
        structural: true,
      }
    }
    case 'addItem': {
      const s = findSection(doc, a.id)
      if (!s) return null
      return { doc: mapSection(doc, a.id, (sec) => ({ ...sec, items: [...sec.items, a.item ?? newItem(sec)] })), label: t('Element added') }
    }
    case 'removeItem':
      return { doc: mapSection(doc, a.id, (s) => ({ ...s, items: s.items.filter((i) => i.id !== a.itemId) })), label: t('Element deleted') }
    case 'move': {
      const list = [...doc.sections]
      const i = list.findIndex((s) => s.id === a.id)
      const j = i + a.dir
      const { min, max } = insertBounds(list)
      if (i < 0 || isPinned(list[i].kind) || isSlot(list[i].kind) || j < min || j >= max) return null
      ;[list[i], list[j]] = [list[j], list[i]]
      return { doc: { ...doc, sections: list }, label: t('Section moved'), structural: true }
    }
    case 'reorder': {
      const byId = new Map(doc.sections.map((s) => [s.id, s]))
      const moved = a.ids.map((id) => byId.get(id)).filter(Boolean) as Section[]
      const rest = doc.sections.filter((s) => !a.ids.includes(s.id))
      const head = rest.filter((s) => s.kind === 'nav' && isPinned(s.kind))
      const tail = rest.filter((s) => !head.includes(s))
      return { doc: { ...doc, sections: [...head, ...moved, ...tail] }, label: t('Section moved'), key: 'reorder', structural: true }
    }
    case 'toggleHidden': {
      const s = findSection(doc, a.id)
      if (!s || isSlot(s.kind)) return null
      return { doc: mapSection(doc, a.id, (sec) => ({ ...sec, hidden: !sec.hidden })), label: s.hidden ? t('Section shown') : t('Section hidden'), structural: true }
    }
    case 'remove': {
      const loc = locate(doc.sections, a.id)
      // Nested container: its cell becomes empty again.
      if (loc?.parent && loc.item) {
        const cell = loc.item.id
        return { doc: mapSection(doc, loc.parent.id, (p) => ({ ...p, items: p.items.map((i) => (i.id === cell ? emptyCell(i) : i)) })), label: t('Container deleted'), structural: true }
      }
      if (doc.sections.some((s) => s.id === a.id && isSlot(s.kind))) return null
      return { doc: { ...doc, sections: doc.sections.filter((s) => s.id !== a.id) }, label: t('Section deleted'), structural: true }
    }
    case 'duplicate': {
      const loc = locate(doc.sections, a.id)
      // Nested container: the copy goes into the next empty sibling cell, or a new cell right after it.
      if (loc?.parent && loc.item) {
        const copy = cloneSection(loc.s, t('{name} (copy)', { name: loc.s.name }))
        const cell = loc.item.id
        return {
          doc: mapSection(doc, loc.parent.id, (p) => {
            const at = p.items.findIndex((i) => i.id === cell)
            const next = p.items[at + 1]
            if (next && !next.title) return { ...p, items: p.items.map((i) => (i === next ? { ...i, title: 'layout', text: '', sub: copy } : i)) }
            const items = [...p.items]
            items.splice(at + 1, 0, { id: uid('c'), title: 'layout', text: '', sub: copy, box: p.items[at].box ? { ...p.items[at].box } : undefined })
            return { ...p, items }
          }),
          label: t('Container duplicated'),
          structural: true,
        }
      }
      const i = doc.sections.findIndex((s) => s.id === a.id)
      if (i < 0 || isPinned(doc.sections[i].kind) || isSlot(doc.sections[i].kind)) return null
      const src = doc.sections[i]
      // A deep copy with fresh ids: tree links, element styles, local styles and nested containers follow
      // the new item ids (patch 0044; before, only free-form sections did and the rest kept stale keys).
      const copy: Section = cloneSection(src, t('{name} (copy)', { name: src.name }))
      const list = [...doc.sections]
      list.splice(i + 1, 0, copy)
      return { doc: { ...doc, sections: list }, label: t('Section duplicated'), structural: true }
    }
    case 'insert': {
      if (isSlot(a.section.kind) && doc.sections.some((s) => isSlot(s.kind))) return null
      const { min, max } = insertBounds(doc.sections)
      const idx = Math.max(min, Math.min(max, a.index))
      const list = [...doc.sections]
      list.splice(idx, 0, a.section)
      return { doc: { ...doc, sections: list }, label: t('{name} added', { name: a.section.name }), structural: true }
    }
    case 'bg':
      return {
        doc: mapSection(doc, a.id, (s) => ({ ...s, bg: { ...s.bg, ...a.patch } })),
        label: a.label ?? t('Background changed'),
        key: a.key ? `bg:${a.id}:${a.key}` : undefined,
      }
    case 'grid':
      return {
        doc: mapSection(doc, a.id, (s) => ({ ...s, grid: { ...s.grid, ...a.patch } })),
        label: t('Grid setting changed'),
        key: a.key ? `g:${a.id}:${a.key}` : undefined,
      }
    case 'itemPatch':
      return {
        doc: mapSection(doc, a.id, (s) => ({ ...s, items: s.items.map((i) => (i.id === a.itemId ? { ...i, ...a.patch } : i)) })),
        label: 'label' in a.patch ? t('Tab name changed') : t('Link changed'),
      }
    case 'dyn':
      return {
        doc: mapSection(doc, a.id, (s) => ({ ...s, items: s.items.map((i) => (i.id === a.itemId ? { ...i, dyn: { ...i.dyn, ...a.patch } } : i)) })),
        label: t('Widget setting changed'),
        key: a.key ? `d:${a.id}:${a.itemId}:${a.key}` : undefined,
      }
    case 'local':
      return {
        doc: mapSection(doc, a.id, (s) => {
          const next = setDecls(s.local, a.el, a.bp, a.st, a.decls)
          return { ...s, local: Object.keys(next).length ? next : undefined }
        }),
        label: t('Responsive style changed'),
        key: a.key ? `l:${a.id}:${a.el}:${a.bp}:${a.st}:${a.key}` : undefined,
      }
    case 'localEntry':
      return {
        doc: mapSection(doc, a.id, (s) => {
          const next = { ...(s.local ?? {}) }
          if (a.entry && a.entry.v.length) next[a.el] = a.entry
          else delete next[a.el]
          return { ...s, local: Object.keys(next).length ? next : undefined }
        }),
        label: a.entry ? t('Responsive style pasted') : t('Responsive style reset'),
      }
    case 'cls':
      return {
        doc: mapSection(doc, a.id, (s) => {
          const next = { ...(s.cls ?? {}) }
          if (a.ids.length) next[a.el] = a.ids
          else delete next[a.el]
          return { ...s, cls: Object.keys(next).length ? next : undefined }
        }),
        label: a.label,
      }
    case 'classes':
      // {} (not undefined) once the last class goes: the host saves only a defined working copy.
      return { doc: { ...doc, wbClasses: a.classes ?? {} }, label: a.label }
    case 'classDecls': {
      const cur = docClasses(doc)?.[a.cid]
      if (!cur) return null
      const next = setDecls(docClasses(doc), a.cid, a.bp, a.st, a.decls)
      // A class keeps its name with no declarations left (setDecls drops an empty entry).
      next[a.cid] = { label: cur.label, v: next[a.cid]?.v ?? [] }
      return { doc: { ...doc, wbClasses: next }, label: t('Class changed'), key: a.key ? `c:${a.cid}:${a.bp}:${a.st}:${a.key}` : undefined }
    }
    case 'classCreate': {
      const withClass = mapSection(doc, a.id, (s) => {
        const own = a.fromOwn ? s.local?.[a.el] : undefined
        const local = { ...(s.local ?? {}) }
        if (own) delete local[a.el]
        const ids = [...(s.cls?.[a.el] ?? []).filter((x) => x !== a.cid), a.cid]
        return { ...s, local: Object.keys(local).length ? local : undefined, cls: { ...(s.cls ?? {}), [a.el]: ids } }
      })
      const own = a.fromOwn ? findSection(doc, a.id)?.local?.[a.el] : undefined
      const v = own ? (JSON.parse(JSON.stringify(own.v)) as LocalEntry['v']) : []
      return { doc: { ...withClass, wbClasses: { ...(docClasses(doc) ?? {}), [a.cid]: { label: a.label, v } } }, label: t('Class created'), structural: true }
    }
    case 'classRename': {
      const cur = docClasses(doc)?.[a.cid]
      if (!cur || !a.label.trim()) return null
      return { doc: { ...doc, wbClasses: { ...docClasses(doc), [a.cid]: { ...cur, label: a.label.trim() } } }, label: t('Class renamed'), key: `cr:${a.cid}` }
    }
    case 'classDelete': {
      const wb = { ...(docClasses(doc) ?? {}) }
      delete wb[a.cid]
      const strip = (s: Section): Section => {
        let cls = s.cls
        if (cls && Object.values(cls).some((ids) => ids.includes(a.cid))) {
          cls = Object.fromEntries(Object.entries(cls).map(([k, ids]) => [k, ids.filter((x) => x !== a.cid)] as const).filter(([, ids]) => ids.length))
          if (!Object.keys(cls).length) cls = undefined
        }
        const items = s.items.some((i) => i.sub) ? s.items.map((i) => (i.sub ? { ...i, sub: strip(i.sub) } : i)) : s.items
        return cls === s.cls && items === s.items ? s : { ...s, cls, items }
      }
      return { doc: { ...doc, sections: doc.sections.map(strip), wbClasses: wb }, label: t('Class deleted'), structural: true }
    }
    case 'setElStyle':
      return { doc: mapSection(doc, a.id, (s) => ({ ...s, els: { ...s.els, [a.el]: a.style } })), label: t('Style pasted') }
    case 'replace':
      return { doc: a.doc, label: a.label, structural: true, key: a.key }
    case 'site': {
      // Changing a colour, font or corner of a design that follows the site style detaches it.
      const patch = doc.site.global && !('global' in a.patch) ? { ...a.patch, global: false } : a.patch
      return { doc: { ...doc, site: { ...doc.site, ...patch } }, label: t('Site style changed'), key: a.key ? `site:${a.key}` : undefined }
    }
    default:
      return null
  }
}

export function historyReducer(state: HistoryState, a: DocAction): HistoryState {
  if (a.type === 'undo' || a.type === 'redo' || a.type === 'jump') {
    const cursor = a.type === 'jump' ? a.cursor : state.cursor + (a.type === 'undo' ? -1 : 1)
    if (cursor < 0 || cursor >= state.entries.length) return state
    return { ...state, cursor, lastKey: undefined, sv: state.sv + 1, rev: state.rev + 1 }
  }
  const current = state.entries[state.cursor].doc
  let res = apply(current, a)
  if (!res) return state
  const now = Date.now()
  const coalesce = !!res.key && res.key === state.lastKey && (now - state.lastAt < 1500 || res.key.startsWith('field:'))
  const kept = state.entries.slice(0, state.cursor + 1)
  // A grid size slider moved on in one drag applies to the grid as it was before the drag, so a
  // step through a smaller size does not empty the cells it passed over (patch 0052).
  if (coalesce && a.type === 'gridSize' && kept.length > 1) res = apply(kept[kept.length - 2].doc, a) ?? res
  const entries = coalesce
    ? [...kept.slice(0, -1), { doc: res.doc, label: res.label, at: now }]
    : [...kept, { doc: res.doc, label: res.label, at: now }].slice(-80)
  return {
    entries,
    cursor: entries.length - 1,
    lastKey: res.key,
    lastAt: now,
    sv: res.structural ? state.sv + 1 : state.sv,
    rev: state.rev + 1,
  }
}

/* ---------- Context ---------- */
export type BasicView = 'list' | 'editor' | 'add' | 'design'
export type StudioTab = 'widgets' | 'components' | 'globals'

export interface Toast {
  id: number
  text: string
  action?: { label: string; run: () => void }
}

export interface PickerState {
  index: number
  step: 'type' | LayoutType
}

export interface BuilderApi extends BuilderExtras {
  doc: DocState
  history: HistoryState
  dispatch: (a: DocAction) => void
  canUndo: boolean
  canRedo: boolean
  mode: Mode
  setMode: (m: Mode) => void
  device: Device
  setDevice: (d: Device) => void
  preview: boolean
  setPreview: (b: boolean) => void
  selection: Selection | null
  select: (sel: Selection | null, opts?: { focus?: boolean; scroll?: boolean }) => void
  /** Several layers selected together (patch 0051); selection is null meanwhile. */
  picks: Selection[]
  /**
   * Adds sel to the selected layers or takes it out; with 'range', selects everything from the last
   * selected layer to sel in order (the rows as listed).
   */
  pick: (sel: Selection, how?: 'toggle' | 'range', order?: Selection[]) => void
  pickAll: () => void
  runOnPicks: (op: 'delete' | 'duplicate' | 'hide') => void
  /** Screen size and zoom of the canvas (patch 0051). */
  view: CanvasView
  setView: (v: CanvasView) => void
  hoverSection: string | null
  setHoverSection: (id: string | null) => void
  activeField: Selection | null
  setActiveField: (f: Selection | null) => void
  focusReq: (Selection & { n: number }) | null
  scrollReq: { id: string; n: number } | null
  basicView: BasicView
  setBasicView: (v: BasicView) => void
  studioTab: StudioTab
  setStudioTab: (t: StudioTab) => void
  /** What was selected when the widget panel was opened over it: the next element goes there. */
  target: Selection | null
  setTarget: (s: Selection | null) => void
  /** Shows the widget panel for the current selection. */
  openWidgets: () => void
  picker: PickerState | null
  boxHint: 'margin' | 'padding' | null
  setBoxHint: (h: 'margin' | 'padding' | null) => void
  setPicker: (p: PickerState | null) => void
  insertAt: number | null
  setInsertAt: (i: number | null) => void
  dragging: Payload | null
  setDragging: (p: Payload | null) => void
  drop: number | null
  setDrop: (i: number | null) => void
  add: (p: Payload, index?: number) => void
  remove: (id: string) => void
  notify: (text: string, action?: Toast['action']) => void
  structureOpen: boolean
  setStructureOpen: (b: boolean) => void
  publishState: 'idle' | 'busy'
  dirty: boolean
  publish: () => void
}

export interface MenuState {
  x: number
  y: number
  sectionId: string
  el?: string
}

export interface Milestones {
  title: boolean
  color: boolean
  section: boolean
  publish: boolean
  dismissed: boolean
}

export interface BuilderExtras {
  clipboard: Section | null
  copySection: (id: string) => void
  pasteSection: (afterId?: string) => void
  styleClipboard: ElStyle | null
  copyStyle: (id: string, el: string) => void
  pasteStyle: (id: string, el: string) => void
  saved: SavedComponent[]
  saveComponent: (id: string, name: string) => void
  /** Pages saved as reusable templates, and saving the open one (patch 0057). */
  savedPages: SavedComponent[]
  savePage: (name: string) => boolean
  removeSaved: (id: string) => void
  menu: MenuState | null
  setMenu: (m: MenuState | null) => void
  paletteOpen: boolean
  setPaletteOpen: (b: boolean) => void
  dialog: 'settings' | 'shortcuts' | 'reset' | { save: string } | null
  setDialog: (d: BuilderExtras['dialog']) => void
  page: PageSettings
  setPage: (p: PageSettings) => void
  /** 'failed': the last autosave was rejected; the next change retries. */
  saveState: 'saved' | 'saving' | 'failed'
  /** The document's stored status (BuilderHost.pageStatus, updated by publish); undefined = unknown. */
  pageStatus?: string
  scrollTo: (id: string) => void
  milestones: Milestones
  setMilestone: (k: keyof Milestones) => void
  resetPage: () => void
}

export const BuilderCtx = createContext<BuilderApi | null>(null)

export function useB() {
  const v = useContext(BuilderCtx)
  if (!v) throw new Error('useB must be used inside <Builder>')
  return v
}
