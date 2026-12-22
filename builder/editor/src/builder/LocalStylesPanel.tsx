/**
 * Device × state styles of the selected element (patch 0044; data: Section.local, localStyles.ts).
 * Studio mode only (the Advanced tab of an element or a layout cell). The device is the editor's own
 * (the top bar's switch), so what the panel edits is what the canvas shows; the state tab shows that
 * state on the canvas without the pointer (forced, below). Values are raw CSS: anything the
 * sanitizer keeps (calc(), var(), clamp(), any unit); an invalid one is not saved.
 */
import { useEffect, useState, type ReactNode } from 'react'
import { ArrowLeft, Plus, RotateCcw, Tag, Trash2, X } from 'lucide-react'
import { EL_NAMES, fieldKind } from './data'
import { t } from './i18n'
import { MAX_CLASSES_PER_ELEMENT, declOK, localValue, newClassId, overrides, trimCss, variantOf, type Device as LDevice, type LocalStyles, type State as LState } from './localStyles'
import { docClasses, hostClassesEditable } from './host'
import { setForced } from './LocalStyle'
import { tokenRef, tokensFor, useDesignTokens } from './designTokens'
import { useB } from './store'
import { Panel, inputCls } from './StudioPanel'
import type { Device, Section } from './types'
import { Segmented, cn } from './ui'

/* ---------- Panel ---------- */

const toLocal = (d: Device): LDevice => (d === 'desktop' ? '' : d)
const DEVICE_LABEL: Record<LDevice, () => string> = { '': () => t('Desktop'), tablet: () => t('Tablet'), mobile: () => t('Mobile') }
const STATE_OPTIONS: LState[] = ['', 'hover', 'focus-visible', 'active']
const STATE_LABEL: Record<LState, () => string> = { '': () => t('Normal'), hover: () => t('Hover'), focus: () => t('Focus'), 'focus-visible': () => t('Focus'), active: () => t('Pressed') }

/** Properties offered while typing (any other property name works too). */
const PROPS = [
  'font-size', 'line-height', 'letter-spacing', 'font-weight', 'text-align', 'text-transform', 'color', 'background', 'background-color',
  'padding', 'padding-top', 'padding-bottom', 'margin', 'margin-top', 'margin-bottom', 'width', 'max-width', 'min-height', 'height',
  'display', 'gap', 'border', 'border-radius', 'box-shadow', 'opacity', 'transform', 'transition', 'position', 'top', 'left', 'z-index', 'order',
]

export function LocalStylesPanel({ s, el }: { s: Section; el: string }) {
  const b = useB()
  const bp = toLocal(b.device)
  const { breakpoints } = useDesignTokens()
  const [st, setSt] = useState<LState>('')
  // What the rows edit: the element's own styles, or one of the site's classes (patch 0049).
  const [cid, setCid] = useState<string | null>(null)
  const classes = docClasses(b.doc)
  const editable = hostClassesEditable()
  const editing = cid && classes?.[cid] && editable ? cid : null
  useEffect(() => setCid(null), [s.id, el])
  // Show the edited state on the canvas; nothing forced once the panel or the state tab goes.
  useEffect(() => {
    setForced(st ? { sectionId: s.id, el, st } : null)
    return () => setForced(null)
  }, [s.id, el, st])

  // The styles and the key the rows read and write.
  const src: LocalStyles | undefined = editing ? classes : s.local
  const key = editing ?? el
  const own = variantOf(src, key, bp, st)
  const set = (decls: Record<string, string | null>, k?: string) =>
    editing ? b.dispatch({ type: 'classDecls', cid: editing, bp, st, decls, key: k }) : b.dispatch({ type: 'local', id: s.id, el, bp, st, decls, key: k })
  const marks = overrides(src, key)
  const has = (d: LDevice, x: LState) => marks.has(`${d}|${x}`)
  // Values this variant inherits (a wider device, or the normal state) and does not set itself.
  const inherited = Object.keys(Object.assign({}, ...(['', 'tablet', 'mobile'] as LDevice[]).flatMap((d) => [variantOf(src, key, d, ''), variantOf(src, key, d, st)])) as Record<string, string>)
    .filter((p) => !(p in own))
    .map((p) => ({ p, from: localValue(src, key, bp, st, p) }))
    .filter((x): x is { p: string; from: NonNullable<typeof x.from> } => !!x.from)
    .sort((x, y) => (x.p < y.p ? -1 : 1))
  const applied = s.cls?.[el] ?? []

  return (
    <Panel title={t('Device and state styles · {v}', { v: EL_NAMES[fieldKind(s, el)] ?? t('Element') })} open={marks.size > 0 || applied.length > 0}>
      {s.kind !== 'code' && (
        <ClassesRow s={s} el={el} applied={applied} classes={classes} editable={editable} editing={editing} onEdit={setCid} hasOwn={overrides(s.local, el).size > 0} />
      )}
      <Segmented<Device>
        id={`lsp-dev-${s.id}`}
        size="sm"
        value={b.device}
        onChange={(d) => b.setDevice(d)}
        options={(['desktop', 'tablet', 'mobile'] as Device[]).map((d) => ({ value: d, label: <Dot on={STATE_OPTIONS.some((x) => has(toLocal(d), x))}>{DEVICE_LABEL[toLocal(d)]()}</Dot> }))}
      />
      <Segmented<LState>
        id={`lsp-st-${s.id}`}
        size="sm"
        value={st}
        onChange={setSt}
        options={STATE_OPTIONS.map((x) => ({ value: x, label: <Dot on={has(bp, x)}>{STATE_LABEL[x]()}</Dot> }))}
      />
      <div className="space-y-1.5">
        {Object.keys(own)
          .sort()
          .map((p) => (
            <DeclRow key={p} prop={p} value={own[p]} onChange={(v) => set({ [p]: v }, p)} onRemove={() => set({ [p]: null })} />
          ))}
        <AddRow onAdd={(p, v) => set({ [p]: v })} taken={own} />
      </div>
      {inherited.length > 0 && (
        <div className="space-y-1">
          <div className="text-[10.5px] font-medium uppercase tracking-wide text-ink-500">{t('Inherited')}</div>
          {inherited.map(({ p, from }) => (
            <button
              key={p}
              type="button"
              title={t('Set a value for this device and state')}
              onClick={() => set({ [p]: from.value }, p)}
              className="flex w-full items-center justify-between gap-2 rounded-[5px] px-1.5 py-1 text-left text-[11.5px] text-ink-400 hover:bg-white/[0.04] hover:text-ink-200"
            >
              <span className="truncate font-mono">
                {p}: {trimCss(from.value)}
              </span>
              <span className="shrink-0 text-[10.5px] text-ink-500">{[from.bp ? DEVICE_LABEL[from.bp]() : t('Desktop'), from.st ? STATE_LABEL[from.st]() : ''].filter(Boolean).join(' · ')}</span>
            </button>
          ))}
        </div>
      )}
      <div className="flex items-start justify-between gap-2">
        <p className="text-[11px] leading-relaxed text-ink-500">
          {editing
            ? t('Raw CSS for this class on {device}, {state}. It changes every element that has the class, on every page, once this page is published.', { device: DEVICE_LABEL[bp](), state: STATE_LABEL[st]() })
            : t('Raw CSS for this element on {device}, {state}. Tablet applies at {tablet} px and below, mobile at {mobile} px and below; what is not set comes from the wider device.', {
                device: DEVICE_LABEL[bp](),
                state: STATE_LABEL[st](),
                tablet: breakpoints.tablet,
                mobile: breakpoints.mobile,
              })}
        </p>
        {Object.keys(own).length > 0 && (
          <button
            type="button"
            title={t('Clear these values')}
            onClick={() => set(Object.fromEntries(Object.keys(own).map((p) => [p, null])))}
            className="mt-0.5 shrink-0 rounded-[5px] p-1 text-ink-500 hover:bg-white/[0.06] hover:text-ink-200"
          >
            <RotateCcw size={13} />
          </button>
        )}
      </div>
    </Panel>
  )
}

/**
 * The element's global classes (patch 0049): a chip per class (click: edit the class, ×: take it
 * off the element), a picker of the site's other classes, and a new class (from the element's own
 * styles when it has some). While a class is edited, its name and delete.
 */
function ClassesRow({ s, el, applied, classes, editable, editing, onEdit, hasOwn }: {
  s: Section
  el: string
  applied: string[]
  classes: LocalStyles | undefined
  editable: boolean
  editing: string | null
  onEdit: (cid: string | null) => void
  hasOwn: boolean
}) {
  const b = useB()
  const [naming, setNaming] = useState(false)
  const [name, setName] = useState('')
  const setIds = (ids: string[], label: string) => b.dispatch({ type: 'cls', id: s.id, el, ids, label })
  const others = Object.entries(classes ?? {})
    .filter(([id]) => !applied.includes(id))
    .sort(([, x], [, y]) => (x.label ?? '').localeCompare(y.label ?? ''))
  const full = applied.length >= MAX_CLASSES_PER_ELEMENT
  const create = () => {
    const label = trimCss(name)
    if (!label || label.length > 80 || /[<>"]/.test(label)) return
    const cid = newClassId(classes)
    b.dispatch({ type: 'classCreate', id: s.id, el, cid, label, fromOwn: hasOwn })
    setNaming(false)
    setName('')
    onEdit(cid)
  }

  if (editing) {
    const c = classes?.[editing]
    return (
      <div className="space-y-1.5 rounded-[6px] bg-accent/10 p-2" data-wb-class-edit="">
        <div className="flex items-center gap-1.5">
          <button type="button" title={t('Back to this element')} onClick={() => onEdit(null)} className="shrink-0 rounded-[5px] p-1 text-ink-400 hover:bg-white/[0.06] hover:text-ink-100">
            <ArrowLeft size={13} />
          </button>
          <Tag size={12} className="shrink-0 text-accent" />
          <input
            key={editing}
            defaultValue={c?.label ?? ''}
            aria-label={t('Class name')}
            onBlur={(e) => e.target.value.trim() && e.target.value !== c?.label && b.dispatch({ type: 'classRename', cid: editing, label: e.target.value })}
            onKeyDown={(e) => e.key === 'Enter' && (e.target as HTMLInputElement).blur()}
            className={cn(inputCls, 'min-w-0 flex-1')}
          />
          <button
            type="button"
            title={t('Delete this class')}
            onClick={() => {
              if (!window.confirm(t('Delete the class "{name}"? Elements on other pages keep their own styles but lose this class once this page is published.', { name: c?.label ?? '' }))) return
              onEdit(null)
              b.dispatch({ type: 'classDelete', cid: editing })
            }}
            className="shrink-0 rounded-[5px] p-1 text-ink-500 hover:bg-white/[0.06] hover:text-red-300"
          >
            <Trash2 size={13} />
          </button>
        </div>
        <p className="text-[11px] text-ink-400">{t('Editing a class: the change shows on every element that has it.')}</p>
      </div>
    )
  }

  return (
    <div className="space-y-1.5" data-wb-classes-row="">
      <div className="flex flex-wrap items-center gap-1">
        {applied.map((id) => {
          const c = classes?.[id]
          return (
            <span key={id} className={cn('inline-flex items-center gap-1 rounded-full py-0.5 pl-2 pr-1 text-[11.5px]', c ? 'bg-accent/15 text-ink-100' : 'bg-white/[0.05] text-ink-500 line-through')}>
              {c && editable ? (
                <button type="button" title={t('Edit this class')} onClick={() => onEdit(id)} className="hover:underline">
                  {c.label}
                </button>
              ) : (
                <span title={c ? undefined : t('This class no longer exists')}>{c?.label ?? id}</span>
              )}
              <button type="button" title={t('Remove the class from this element')} onClick={() => setIds(applied.filter((x) => x !== id), t('Class removed'))} className="rounded-full p-0.5 text-ink-500 hover:text-ink-100">
                <X size={11} />
              </button>
            </span>
          )
        })}
        {!full && others.length > 0 && (
          <select
            value=""
            aria-label={t('Add a class')}
            onChange={(e) => e.target.value && setIds([...applied, e.target.value], t('Class added'))}
            className={cn(inputCls, 'h-6 w-auto py-0 text-[11.5px]')}
          >
            <option value="">{t('+ Class')}</option>
            {others.map(([id, c]) => (
              <option key={id} value={id}>
                {c.label}
              </option>
            ))}
          </select>
        )}
        {!full && editable && !naming && (
          <button type="button" onClick={() => setNaming(true)} className="inline-flex items-center gap-1 rounded-[5px] px-1.5 py-0.5 text-[11.5px] text-ink-400 hover:bg-white/[0.06] hover:text-ink-100">
            <Plus size={11} />
            {hasOwn ? t('Class from these styles') : t('New class')}
          </button>
        )}
      </div>
      {naming && (
        <div className="flex items-center gap-1.5">
          <input
            autoFocus
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder={t('Class name')}
            maxLength={80}
            onKeyDown={(e) => {
              if (e.key === 'Enter') create()
              if (e.key === 'Escape') setNaming(false)
            }}
            className={cn(inputCls, 'min-w-0 flex-1')}
          />
          <button type="button" disabled={!trimCss(name)} onClick={create} className="shrink-0 rounded-[5px] bg-accent px-2 py-1 text-[11.5px] font-medium text-white disabled:opacity-40">
            {t('Create')}
          </button>
        </div>
      )}
    </div>
  )
}

function Dot({ on, children }: { on: boolean; children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-1">
      {children}
      {on && <span className="size-1.5 rounded-full bg-accent" aria-hidden />}
    </span>
  )
}

/** One declaration: the value is saved on Enter or blur when it is valid CSS for the property. */
function DeclRow({ prop, value, onChange, onRemove }: { prop: string; value: string; onChange: (v: string) => void; onRemove: () => void }) {
  const [draft, setDraft] = useState(value)
  useEffect(() => setDraft(value), [value])
  const ok = declOK(prop, draft)
  const commit = () => {
    if (ok && draft !== value) onChange(draft)
    else if (!ok) setDraft(value)
  }
  return (
    <div className="flex items-center gap-1.5">
      <span className="w-[104px] shrink-0 truncate font-mono text-[11.5px] text-ink-300" title={prop}>
        {prop}
      </span>
      <TokenList id={`lsp-tok-${prop}`} prop={prop} />
      <input
        value={draft}
        list={`lsp-tok-${prop}`}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={commit}
        onKeyDown={(e) => {
          if (e.key === 'Enter') commit()
          if (e.key === 'Escape') setDraft(value)
        }}
        aria-invalid={!ok || undefined}
        className={cn(inputCls, 'min-w-0 flex-1 font-mono', !ok && 'border-red-400/70')}
      />
      <button type="button" title={t('Remove')} onClick={onRemove} className="shrink-0 rounded-[5px] p-1 text-ink-500 hover:bg-white/[0.06] hover:text-ink-200">
        <X size={12} />
      </button>
    </div>
  )
}

/** The design tokens a property can read, offered while typing its value. */
function TokenList({ id, prop }: { id: string; prop: string }) {
  const { vars } = useDesignTokens()
  return (
    <datalist id={id}>
      {tokensFor(prop, vars).map((v) => (
        <option key={v.name} value={tokenRef(v)} label={`${v.name} · ${v.value}`} />
      ))}
    </datalist>
  )
}

function AddRow({ onAdd, taken }: { onAdd: (prop: string, value: string) => void; taken: Record<string, string> }) {
  const [prop, setProp] = useState('')
  const [value, setValue] = useState('')
  const p = trimCss(prop).toLowerCase()
  const ok = !!p && !!trimCss(value) && declOK(p, value)
  const add = () => {
    if (!ok) return
    onAdd(p, value)
    setProp('')
    setValue('')
  }
  const listId = 'lsp-props'
  return (
    <div className="flex items-center gap-1.5">
      <input
        value={prop}
        onChange={(e) => setProp(e.target.value)}
        placeholder={t('property')}
        list={listId}
        className={cn(inputCls, 'w-[104px] shrink-0 font-mono')}
        onKeyDown={(e) => e.key === 'Enter' && add()}
      />
      <datalist id={listId}>
        {PROPS.filter((x) => !(x in taken)).map((x) => (
          <option key={x} value={x} />
        ))}
      </datalist>
      <TokenList id="lsp-tok-new" prop={p} />
      <input
        value={value}
        list="lsp-tok-new"
        onChange={(e) => setValue(e.target.value)}
        placeholder={t('value')}
        className={cn(inputCls, 'min-w-0 flex-1 font-mono', value && !ok && p && 'border-red-400/70')}
        onKeyDown={(e) => e.key === 'Enter' && add()}
      />
      <button type="button" title={t('Add')} disabled={!ok} onClick={add} className="shrink-0 rounded-[5px] p-1 text-ink-400 enabled:hover:bg-white/[0.06] enabled:hover:text-ink-100 disabled:opacity-40">
        <Plus size={13} />
      </button>
    </div>
  )
}
