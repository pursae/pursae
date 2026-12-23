import { useCallback, useEffect, useMemo, useReducer, useRef, useState, useSyncExternalStore } from 'react'
import { isSavedPage, packPage } from './variants/pages'
import { AnimatePresence, MotionConfig, motion } from 'motion/react'
import { ChevronLeft, ChevronRight, Monitor, Smartphone, X } from 'lucide-react'
import { BasicPanel } from './BasicPanel'
import { Canvas } from './Canvas'
import { StructurePanel, StudioPanel } from './StudioPanel'
import { TopBar } from './TopBar'
import { CommandPalette } from './CommandPalette'
import { AiChat } from './ai/AiChat'
import { AiProvider } from './ai/AiProvider'
import { AiSettings } from './ai/AiSettings'
import { AiSidePanel } from './ai/AiSidePanel'
import { ContextMenu } from './ContextMenu'
import { deleteSelection, duplicateSelection, parentSelection } from './selectionActions'
import { allPicks, livePicks, rangePicks, runPicks, togglePick } from './picks'
import { PickBar } from './CanvasBars'
import { DEFAULT_VIEW, readView, type CanvasView } from './view'
import { elementsSeam } from './elementsSeam'
import { setHandOver } from './openEdits'
import { Dialogs } from './Dialogs'
import { LibraryHost } from './variants/LibraryHost'
import { blankDoc, cloneSection, findSection, initialDoc, isSlot, locate, normalizeDoc } from './data'
import { placeInSelection, sectionFor } from './addWidget'
import { withSiteStyle } from './siteStyleHost'
import { getHost, hostAi, hostStartContent, hostTemplate, hostThemeParts } from './host'
import { starterDoc } from './dynamic/starters'
import { BuilderCtx, historyReducer, initHistory, insertBounds, useB, type BasicView, type BuilderApi, type BuilderExtras, type MenuState, type Milestones, type PickerState, type StudioTab, type Toast } from './store'
import type { Device, DocState, ElStyle, Mode, PageSettings, Payload, SavedComponent, Section, Selection } from './types'
import { cn, ease } from './ui'
import { t } from './i18n'
import { isUnpublished, publishDirty } from './pageStatus'

const PANEL_W = 316
/** On a phone the panel and the page take turns: PhoneBar switches between them. */
const PHONE = '(max-width: 767px)'
const phoneQuery = () => (typeof window.matchMedia === 'function' ? window.matchMedia(PHONE) : null)
const onPhoneChange = (cb: () => void) => {
  const q = phoneQuery()
  q?.addEventListener('change', cb)
  return () => q?.removeEventListener('change', cb)
}
const isPhone = () => !!phoneQuery()?.matches
const noSubscribe = () => () => {}
const notPending = () => false

const DEFAULT_PAGE: PageSettings = { title: 'New page', slug: '', description: '', indexable: true }

/**
 * The doc a page starts from when nothing is stored: a template's starter (template mode), else an
 * empty page (patch 0026: never the product demo) — with the page's own text when it has some
 * (hostStartContent: written in the WordPress editor before).
 */
function freshDoc(): DocState {
  const tpl = hostTemplate()
  if (tpl) return withSiteStyle(starterDoc(tpl.type, tpl.starter))
  return withSiteStyle(blankDoc(hostStartContent()))
}

/** The switch at the bottom of a phone screen: the page or the panel, and the width the page is shown at. */
function PhoneBar({ page, show }: { page: boolean; show: (page: boolean) => void }) {
  const b = useB()
  const narrow = b.device === 'mobile'
  return (
    <div className="relative z-[57] shrink-0 border-t border-white/[0.07] bg-ink-900 px-3 pb-[max(8px,env(safe-area-inset-bottom))] pt-2">
      {narrow && <p className="pb-1.5 text-center text-[11px] leading-snug text-ink-400">{t('Phone view: style changes apply to phones only.')}</p>}
      <div className="flex gap-2">
        <div role="group" aria-label={t('Page or panel')} className="flex flex-1 rounded-[9px] bg-black/40 p-[3px] ring-1 ring-white/[0.07]">
          {[true, false].map((v) => (
            <button
              key={String(v)}
              type="button"
              aria-pressed={page === v}
              onClick={() => show(v)}
              className={cn('h-9 flex-1 rounded-[7px] text-[13px] font-semibold', page === v ? 'bg-white text-[#2f4bd8]' : 'text-ink-300')}
            >
              {v ? t('Page') : b.selection ? t('Edit selection') : t('Panel')}
            </button>
          ))}
        </div>
        <button
          type="button"
          onClick={() => b.setDevice(narrow ? 'desktop' : 'mobile')}
          className="flex h-[42px] items-center gap-1.5 rounded-[9px] bg-white/[0.06] px-3 text-[12px] font-medium text-ink-200"
        >
          {narrow ? <Monitor size={15} /> : <Smartphone size={15} />}
          {narrow ? t('Desktop') : t('Mobile')}
        </button>
      </div>
    </div>
  )
}

export default function Builder() {
  const host = useMemo(getHost, [])
  const aiOn = hostAi(host).enabled
  const template = useMemo(() => hostTemplate(host), [host])
  const [loaded] = useState(() => normalizeDoc(host.loadDoc()))
  const [history, dispatch] = useReducer(historyReducer, loaded, (d) => initHistory(d ?? freshDoc()))
  const doc = history.entries[history.cursor].doc

  // Simple or Studio: the one this user worked in last.
  const [mode, setModeRaw] = useState<Mode>(() => (host.storage.get<Mode>('mode', 'basic') === 'studio' ? 'studio' : 'basic'))
  const phone = useSyncExternalStore(onPhoneChange, isPhone)
  // On a phone the page starts at phone width, readable without zooming.
  const [device, setDevice] = useState<Device>(() => (isPhone() ? 'mobile' : 'desktop'))
  const [preview, setPreview] = useState(false)
  const [collapsed, setCollapsed] = useState(isPhone)
  const [selection, setSelection] = useState<Selection | null>(null)
  const [target, setTarget] = useState<Selection | null>(null)
  const [picks, setPicks] = useState<Selection[]>([])
  const pickAnchor = useRef<Selection | null>(null)
  const [view, setViewRaw] = useState<CanvasView>(() => readView(host.storage.get('canvas-view', DEFAULT_VIEW)))
  const setView = useCallback(
    (v: CanvasView) => {
      setViewRaw(v)
      host.storage.set('canvas-view', v)
    },
    [host],
  )
  const [hoverSection, setHoverSection] = useState<string | null>(null)
  const [activeField, setActiveField] = useState<Selection | null>(null)
  const [focusReq, setFocusReq] = useState<BuilderApi['focusReq']>(null)
  const [scrollReq, setScrollReq] = useState<BuilderApi['scrollReq']>(null)
  const [basicView, setBasicView] = useState<BasicView>('list')
  const [studioTab, setStudioTab] = useState<StudioTab>('widgets')
  const [insertAt, setInsertAt] = useState<number | null>(null)
  const [picker, setPicker] = useState<PickerState | null>(null)
  const [boxHint, setBoxHint] = useState<'margin' | 'padding' | null>(null)
  const [dragging, setDragging] = useState<Payload | null>(null)
  const [drop, setDrop] = useState<number | null>(null)
  const [toasts, setToasts] = useState<Toast[]>([])
  const [structureOpen, setStructureOpen] = useState(() => !isPhone())
  const [publishState, setPublishState] = useState<'idle' | 'busy'>('idle')
  // A template that is not live (never published, or disabled) can be published as is, even when
  // a stored doc or a restored draft was loaded.
  // A page that was never published (draft) can be published as is too.
  const [pageStatus, setPageStatus] = useState(host.pageStatus)
  const [publishedRev, setPublishedRev] = useState(() => ((template && (!loaded || template.live === false)) || isUnpublished(host.pageStatus) || host.restoredDraft ? -1 : 0))
  const canvasArea = useRef<HTMLDivElement>(null)
  const [clipboard, setClipboard] = useState<Section | null>(null)
  const [styleClipboard, setStyleClipboard] = useState<ElStyle | null>(null)
  const [saved, setSaved] = useState<SavedComponent[]>(() => host.storage.get('saved', []))
  const [menu, setMenu] = useState<MenuState | null>(null)
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [dialog, setDialog] = useState<BuilderExtras['dialog']>(null)
  const [page, setPage] = useState<PageSettings>(() => {
    const p = { ...DEFAULT_PAGE, ...host.loadPage() }
    // A new page under the theme's header and footer templates (contract §11.4).
    return !loaded && !p.layout && hostThemeParts(host) ? { ...p, layout: 'site' } : p
  })
  const initialPage = useRef(page)
  // The page settings of the last publish (or as opened): a settings-only change enables Publish too.
  const [publishedPageJson, setPublishedPageJson] = useState(() => JSON.stringify(page))
  const pageJson = useMemo(() => JSON.stringify(page), [page])
  const hostPending = useSyncExternalStore(host.publishPending?.subscribe ?? noSubscribe, host.publishPending?.get ?? notPending)
  const [saveState, setSaveState] = useState<'saved' | 'saving' | 'failed'>('saved')
  const [flags, setFlags] = useState<Pick<Milestones, 'section' | 'publish' | 'dismissed'>>(() => host.storage.get('flags', { section: false, publish: false, dismissed: false }))

  const notify = useCallback<BuilderApi['notify']>((text, action) => {
    const id = Date.now() + Math.random()
    setToasts((tv) => [...tv.slice(-2), { id, text, action }])
    window.setTimeout(() => setToasts((tv) => tv.filter((x) => x.id !== id)), action ? 5000 : 2600)
  }, [])

  const select = useCallback<BuilderApi['select']>(
    (sel, opts) => {
      setSelection(sel)
      setPicks((p) => (p.length ? [] : p))
      if (sel) {
        if (mode === 'basic') setBasicView('editor')
        if (opts?.focus && sel.el) setFocusReq({ ...sel, n: Date.now() })
        if (opts?.scroll) setScrollReq({ id: sel.sectionId, n: Date.now() })
      } else {
        setBasicView((v) => (v === 'editor' ? 'list' : v))
      }
    },
    [mode],
  )

  /* ---------- Several layers at once (patch 0051) ---------- */
  const setPicked = useCallback((list: Selection[]) => {
    setPicks(list)
    setSelection(null)
    setBasicView((v) => (v === 'editor' ? 'list' : v))
  }, [])
  const pick = useCallback<BuilderApi['pick']>(
    (sel, how = 'toggle', order = []) => {
      if (how === 'range') return setPicked(rangePicks(order, pickAnchor.current, sel))
      const next = togglePick(picks.length ? picks : selection ? [selection] : [], sel)
      pickAnchor.current = sel
      if (next.length > 1) setPicked(next)
      else select(next[0] ?? null)
    },
    [picks, selection, select, setPicked],
  )
  const pickAll = useCallback(() => {
    // A page the host's element editor draws has its own single selection.
    if (elementsSeam()?.handles(doc)) return
    const all = allPicks(doc)
    if (!all.length) return
    pickAnchor.current = all[0]
    setPicked(all)
  }, [doc, setPicked])
  const runOnPicks = useCallback<BuilderApi['runOnPicks']>(
    (op) => {
      const r = runPicks(doc, picks, op)
      if (!r.done) {
        if (r.note) notify(r.note)
        return
      }
      const v = { n: r.done }
      const label = op === 'delete' ? t('{n} layers deleted', v) : op === 'duplicate' ? t('{n} layers duplicated', v) : t('Visibility of {n} layers changed', v)
      dispatch({ type: 'replace', doc: r.doc, label })
      if (op === 'delete') setPicks([])
      notify(label, { label: t('Undo'), run: () => dispatch({ type: 'undo' }) })
    },
    [doc, picks, notify],
  )
  // One selected layer (a click, a new section, undo…) ends the multiple selection and is where a Shift range starts.
  useEffect(() => {
    if (!selection) return
    setTarget(null)
    pickAnchor.current = selection
    setPicks((p) => (p.length ? [] : p))
  }, [selection])
  useEffect(() => setPicks((p) => livePicks(doc, p)), [doc])

  const setMode = useCallback(
    (m: Mode) => {
      if (m === mode || (m === 'ai' && !aiOn)) return
      setModeRaw(m)
      if (m !== 'ai') host.storage.set('mode', m)
      setInsertAt(null)
      setBasicView(selection ? 'editor' : 'list')
      notify(m === 'basic' ? t('Simple mode · only what you need') : m === 'studio' ? t('Studio · every tool available') : t('AI · edit by chatting'))
    },
    [mode, selection, notify, aiOn, host],
  )

  const openWidgets = useCallback(() => {
    if (selection) setTarget(selection)
    select(null)
    setStudioTab('widgets')
  }, [selection, select])

  const add = useCallback<BuilderApi['add']>(
    (p, index) => {
      const { sections } = doc
      // A click with a container cell (or a custom form) selected: the element goes in there.
      const placed = index == null && insertAt == null ? placeInSelection(doc, selection ?? target, p) : null
      if (isPhone()) setCollapsed(true) // the page is behind the panel: show what was added
      if (placed) {
        dispatch({ type: 'replace', doc: placed.doc, label: t('{label} added', { label: p.label }) })
        setFlags((f) => ({ ...f, section: true }))
        setSelection(placed.select)
        if (mode === 'basic') setBasicView('editor')
        notify(t('{label} added', { label: p.label }))
        return
      }
      const selIdx = sections.findIndex((s) => s.id === locate(sections, (selection ?? target)?.sectionId)?.root.id)
      const at = index ?? insertAt ?? (selIdx >= 0 ? selIdx + 1 : insertBounds(sections).max)
      // Flexbox / Grid without a structure: ask for the structure first, Elementor-style.
      if (p.kind === 'layout' && !p.section && !p.content?.structure) {
        setPicker({ index: at, step: p.content?.type === 'grid' ? 'grid' : p.content?.type === 'flex' ? 'flex' : 'type' })
        setInsertAt(null)
        return
      }
      const section = sectionFor(p)
      dispatch({ type: 'insert', section, index: at })
      setFlags((f) => ({ ...f, section: true }))
      setInsertAt(null)
      setSelection(p.cell && section.items[0] ? { sectionId: section.id, el: `items.${section.items[0].id}.text` } : { sectionId: section.id })
      if (mode === 'basic') setBasicView('editor')
      window.setTimeout(() => setScrollReq({ id: section.id, n: Date.now() }), 80)
      notify(t('{label} added', { label: p.label }))
    },
    [doc, selection, target, insertAt, mode, notify],
  )

  const remove = useCallback(
    (id: string) => {
      const s = findSection(doc, id)
      if (s && isSlot(s.kind) && doc.sections.some((x) => x.id === id)) return
      dispatch({ type: 'remove', id })
      if (selection?.sectionId === id) {
        setSelection(null)
        setBasicView((v) => (v === 'editor' ? 'list' : v))
      }
      notify(t('{v} deleted', { v: s?.name ?? t('Section') }), { label: t('Undo'), run: () => dispatch({ type: 'undo' }) })
    },
    [doc, selection, notify],
  )

  const publishing = useRef(false)
  const publish = useCallback(() => {
    if (publishing.current) return
    publishing.current = true
    setPublishState('busy')
    const rev = history.rev
    const input = { doc, page }
    Promise.resolve()
      .then(() => (host.beforePublish ? host.beforePublish(input) : true))
      .then((go) => (go === false ? null : host.publish(input).then((r) => ({ r }))))
      .then((out) => {
        if (!out) return
        const { r } = out
        setPublishedRev(rev)
        setPublishedPageJson(JSON.stringify(input.page))
        if (r?.status) setPageStatus(r.status)
        setFlags((f) => ({ ...f, publish: true }))
        notify(r?.message || t('Page published'))
      })
      .catch((e: unknown) => notify(e instanceof Error && e.message ? e.message : t('The page could not be published')))
      .finally(() => {
        publishing.current = false
        setPublishState('idle')
      })
  }, [host, history.rev, doc, page, notify])

  /* ---------- Autosave ---------- */
  const saveSeq = useRef(0)
  useEffect(() => {
    if (history.rev === 0 && page === initialPage.current) return
    setSaveState('saving')
    let sent = false
    const send = () => {
      if (sent) return
      sent = true
      const seq = ++saveSeq.current
      new Promise<void>((resolve) => resolve(host.saveDraft(doc, page))).then(
          () => {
            if (seq === saveSeq.current) setSaveState('saved')
          },
          (e: unknown) => {
            if (seq === saveSeq.current) setSaveState('failed')
            // A quiet failure was already reported by the host in a lasting notice (e.g. a page too large to save).
            if ((e as { quiet?: boolean } | null)?.quiet) return
            notify(e instanceof Error && e.message ? e.message : t('Changes could not be saved'))
          },
        )
    }
    // Leaving the page does not wait for the timer (openEdits.ts).
    setHandOver(send)
    const tv = window.setTimeout(send, host.autosaveDelay ?? 500)
    return () => window.clearTimeout(tv)
  }, [host, history.rev, doc, page, notify])
  useEffect(() => host.storage.set('saved', saved), [host, saved])
  useEffect(() => host.storage.set('flags', flags), [host, flags])

  /* ---------- Clipboard & saved components ---------- */
  const copySection = useCallback(
    (id: string) => {
      const s = findSection(doc, id)
      if (!s || isSlot(s.kind)) return
      setClipboard(s)
      notify(t('{name} copied · paste with ⌘V', { name: s.name }))
    },
    [doc, notify],
  )
  const pasteSection = useCallback(
    (afterId?: string) => {
      if (!clipboard) return
      const ref = afterId ?? selection?.sectionId
      const root = locate(doc.sections, ref)?.root.id
      const idx = root ? doc.sections.findIndex((s) => s.id === root) + 1 : insertBounds(doc.sections).max
      const section = cloneSection(clipboard)
      dispatch({ type: 'insert', section, index: idx })
      setSelection({ sectionId: section.id })
      window.setTimeout(() => setScrollReq({ id: section.id, n: Date.now() }), 80)
      notify(t('{name} pasted', { name: section.name }))
    },
    [clipboard, doc, selection, notify],
  )
  const copyStyle = useCallback(
    (id: string, el: string) => {
      const s = findSection(doc, id)
      const { hide: _h, removed: _r, ...style } = s?.els?.[el] ?? {}
      setStyleClipboard(style)
      notify(t('Style copied'))
    },
    [doc, notify],
  )
  const pasteStyle = useCallback(
    (id: string, el: string) => {
      if (!styleClipboard) return
      const own = findSection(doc, id)?.els?.[el]
      dispatch({ type: 'setElStyle', id, el, style: { ...styleClipboard, ...(own?.hide ? { hide: true } : {}), ...(own?.removed ? { removed: true } : {}) } })
      notify(t('Style pasted'))
    },
    [doc, styleClipboard, notify],
  )
  const saveComponent = useCallback(
    (id: string, name: string) => {
      const s = findSection(doc, id)
      if (!s || isSlot(s.kind)) return
      setSaved((list) => [{ id: `${Date.now()}`, name: name || s.name, section: cloneSection(s, name || s.name) }, ...list])
      notify(t('Saved to your components as “{v}”', { v: name || s.name }))
    },
    [doc, notify],
  )
  const savePage = useCallback(
    (name: string) => {
      const section = packPage(doc, name)
      if (!section) return false
      setSaved((list) => [{ id: `${Date.now()}`, name, section }, ...list])
      notify(t('Saved to your page templates as “{v}”', { v: name }))
      return true
    },
    [doc, notify],
  )
  const savedSections = useMemo(() => saved.filter((c) => !isSavedPage(c)), [saved])
  const savedPages = useMemo(() => saved.filter(isSavedPage), [saved])
  const removeSaved = useCallback((id: string) => setSaved((l) => l.filter((x) => x.id !== id)), [])
  const scrollTo = useCallback((id: string) => setScrollReq({ id, n: Date.now() }), [])
  const resetPage = useCallback(() => {
    // An empty page (a template: its starter), never the product demo (patch 0026).
    const tpl = hostTemplate()
    dispatch({ type: 'replace', doc: withSiteStyle(tpl ? starterDoc(tpl.type, tpl.starter) : { ...blankDoc(), site: doc.site }), label: t('Page reset') })
    setSelection(null)
    setBasicView('list')
    notify(t('The page is empty again'), { label: t('Undo'), run: () => dispatch({ type: 'undo' }) })
  }, [notify, doc.site])

  const hero = doc.sections.find((s) => s.kind === 'hero')
  const milestones: Milestones = {
    title: !!hero && (hero.content.title !== t('A clear headline') || hero.content.accent !== t('about what you offer.')),
    color: doc.site.brand !== initialDoc.site.brand || doc.site.fontPair !== initialDoc.site.fontPair || doc.site.corners !== initialDoc.site.corners,
    ...flags,
  }
  const setMilestone = useCallback((k: keyof Milestones) => {
    if (k === 'section' || k === 'publish' || k === 'dismissed') setFlags((f) => ({ ...f, [k]: true }))
  }, [])

  // Keep selection valid after undo/redo/removal.
  useEffect(() => {
    const s = selection && findSection(doc, selection.sectionId)
    if (selection && !s) {
      setSelection(null)
      setBasicView((v) => (v === 'editor' ? 'list' : v))
    } else if (s && selection?.el?.startsWith('items.') && !s.items.some((i) => i.id === selection.el!.split('.')[1])) {
      setSelection({ sectionId: s.id })
    }
  }, [doc, selection])

  // Keyboard shortcuts
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const tv = e.target as HTMLElement
      const typing = tv.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(tv.tagName)
      const mod = e.metaKey || e.ctrlKey
      const key = e.key.toLowerCase()
      const textSelected = !!window.getSelection()?.toString()
      if (mod && key === 'k') {
        e.preventDefault()
        setPaletteOpen((o) => !o)
        return
      }
      if (mod && key === 's') {
        e.preventDefault()
        notify(t('Changes are saved automatically'))
        return
      }
      // Select all: the page's layers, never the text of the editor itself. In a text field it stays the field's own.
      if (mod && key === 'a' && !e.shiftKey && !e.altKey) {
        const field = tv.isContentEditable || tv.tagName === 'TEXTAREA' || (tv.tagName === 'INPUT' && !/^(checkbox|radio|range|color|button|submit)$/.test((tv as HTMLInputElement).type))
        if (field) return
        e.preventDefault()
        if (!preview && !dialog && !paletteOpen && !tv.closest('[role="dialog"]')) pickAll()
        return
      }
      if (picks.length && !typing) {
        if ((mod && key === 'd') || (!mod && (e.key === 'Delete' || e.key === 'Backspace'))) {
          e.preventDefault()
          if (!e.repeat && !preview) runOnPicks(key === 'd' ? 'duplicate' : 'delete')
          return
        }
        if (e.key === 'Escape' && !menu && !preview && !picker) {
          setPicks([])
          return
        }
      }
      const sel = { doc, dispatch, select, notify, remove }
      if (!typing && mod && key === 'd' && selection) {
        e.preventDefault()
        duplicateSelection(sel, selection)
        return
      }
      if (!typing && mod && key === 'c' && selection && !textSelected) {
        copySection(selection.sectionId)
        return
      }
      if (!typing && mod && key === 'v' && clipboard) {
        e.preventDefault()
        pasteSection()
        return
      }
      if (!typing && e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown') && selection) {
        e.preventDefault()
        dispatch({ type: 'move', id: selection.sectionId, dir: e.key === 'ArrowUp' ? -1 : 1 })
        return
      }
      if (!typing && e.key === '?') {
        setDialog('shortcuts')
        return
      }
      if (mod && e.key.toLowerCase() === 'z' && !typing) {
        e.preventDefault()
        dispatch({ type: e.shiftKey ? 'redo' : 'undo' })
      } else if (mod && e.key.toLowerCase() === 'y' && !typing) {
        e.preventDefault()
        dispatch({ type: 'redo' })
      } else if (e.key === 'Escape' && !typing) {
        if (menu) setMenu(null)
        else if (preview) setPreview(false)
        else if (picker) setPicker(null)
        else select(parentSelection(doc, selection))
      } else if (!typing && !mod && e.key.toLowerCase() === 'p') {
        setPreview((p) => !p)
      } else if (!typing && e.key === '/' && mode === 'studio') {
        e.preventDefault()
        openWidgets()
        window.setTimeout(() => document.getElementById('widget-search')?.focus(), 320)
      } else if (!typing && !mod && !preview && (e.key === 'Delete' || e.key === 'Backspace') && selection) {
        // Only the selected item: element, cell content, container or (if the section itself is selected) the section.
        e.preventDefault()
        if (!e.repeat) deleteSelection(sel, selection)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [preview, select, selection, doc, remove, mode, picker, menu, clipboard, copySection, pasteSection, notify, picks, pickAll, runOnPicks, dialog, paletteOpen])

  const api: BuilderApi = useMemo(
    () => ({
      doc,
      history,
      dispatch,
      canUndo: history.cursor > 0,
      canRedo: history.cursor < history.entries.length - 1,
      mode,
      setMode,
      device,
      setDevice,
      preview,
      setPreview,
      selection,
      select,
      picks,
      pick,
      pickAll,
      runOnPicks,
      view,
      setView,
      hoverSection,
      setHoverSection,
      activeField,
      setActiveField,
      focusReq,
      scrollReq,
      basicView,
      setBasicView,
      studioTab,
      target,
      setTarget,
      openWidgets,
      setStudioTab,
      picker,
      setPicker,
      boxHint,
      setBoxHint,
      insertAt,
      setInsertAt,
      dragging,
      setDragging,
      drop,
      setDrop,
      add,
      remove,
      notify,
      structureOpen,
      setStructureOpen,
      publishState,
      dirty: publishDirty({ rev: history.rev, publishedRev, pageJson, publishedPageJson, hostPending }),
      publish,
      clipboard,
      copySection,
      pasteSection,
      styleClipboard,
      copyStyle,
      pasteStyle,
      saved: savedSections,
      saveComponent,
      savedPages,
      savePage,
      removeSaved,
      menu,
      setMenu,
      paletteOpen,
      setPaletteOpen,
      dialog,
      setDialog,
      page,
      setPage,
      saveState,
      pageStatus,
      scrollTo,
      milestones,
      setMilestone,
      resetPage,
    }),
    [doc, history, mode, setMode, device, preview, selection, select, picks, pick, pickAll, runOnPicks, view, setView, hoverSection, activeField, focusReq, scrollReq, basicView, studioTab, target, openWidgets, picker, boxHint, insertAt, dragging, drop, add, remove, notify, structureOpen, publishState, publishedRev, pageJson, publishedPageJson, hostPending, publish, clipboard, copySection, pasteSection, styleClipboard, copyStyle, pasteStyle, savedSections, saveComponent, savedPages, savePage, removeSaved, menu, paletteOpen, dialog, page, saveState, pageStatus, scrollTo, milestones, setMilestone, resetPage],
  )

  const panelOpen = !preview && !collapsed

  return (
    <MotionConfig reducedMotion="user">
      <BuilderCtx.Provider value={api}>
        <AiProvider>
        <div className="flex h-full flex-col">
          <TopBar />
          <div className="relative flex min-h-0 flex-1">
            <motion.aside
              initial={false}
              animate={{ width: panelOpen ? (phone ? '100%' : PANEL_W) : 0 }}
              transition={{ duration: phone ? 0 : 0.42, ease }}
              className={cn('overflow-hidden border-white/[0.07] bg-ink-900', phone ? 'absolute inset-y-0 left-0 z-[56]' : 'relative shrink-0 border-r')}
            >
              <div className="absolute inset-y-0 left-0" style={{ width: phone ? '100vw' : PANEL_W }}>
                <AnimatePresence initial={false}>
                  <motion.div
                    key={mode}
                    initial={{ opacity: 0, x: mode === 'basic' ? -24 : 24, filter: 'blur(6px)' }}
                    animate={{ opacity: 1, x: 0, filter: 'blur(0px)' }}
                    exit={{ opacity: 0, x: mode === 'basic' ? 24 : -24, filter: 'blur(6px)' }}
                    transition={{ duration: 0.36, ease }}
                    className="absolute inset-0"
                  >
                    {mode === 'basic' ? <BasicPanel /> : mode === 'studio' || !aiOn ? <StudioPanel /> : <AiSidePanel />}
                  </motion.div>
                </AnimatePresence>
              </div>
            </motion.aside>

            <div ref={canvasArea} className="relative flex min-w-0 flex-1">
              {!preview && !phone && (
                <button
                  type="button"
                  aria-label={collapsed ? t('Open panel') : t('Close panel')}
                  onClick={() => setCollapsed((c) => !c)}
                  className="absolute left-0 top-1/2 z-40 grid h-12 w-4 -translate-y-1/2 place-items-center rounded-r-md bg-ink-800 text-ink-400 ring-1 ring-white/10 transition hover:w-5 hover:text-white"
                >
                  {collapsed ? <ChevronRight size={13} /> : <ChevronLeft size={13} />}
                </button>
              )}
              <Canvas />
              <PickBar />
              <AnimatePresence>
                {aiOn && mode === 'ai' && !preview && (
                  <motion.div key="ai-chat" className="pointer-events-none absolute inset-0 z-[55]" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.3 }}>
                    <AiChat />
                  </motion.div>
                )}
              </AnimatePresence>
              <AnimatePresence>{mode === 'studio' && structureOpen && !preview && <StructurePanel key="structure" constraints={canvasArea} />}</AnimatePresence>
              <AnimatePresence>
                {preview && (
                  <motion.button
                    type="button"
                    initial={{ opacity: 0, y: -10 }}
                    animate={{ opacity: 1, y: 0 }}
                    exit={{ opacity: 0, y: -10 }}
                    onClick={() => setPreview(false)}
                    className="absolute left-1/2 top-4 z-50 flex h-9 -translate-x-1/2 items-center gap-2 rounded-full bg-black/80 pl-4 pr-3 text-[12.5px] font-medium text-white shadow-xl backdrop-blur"
                  >
                    {t('Preview · back to editing')} <kbd className="rounded bg-white/15 px-1.5 font-mono text-[10.5px]">Esc</kbd>
                  </motion.button>
                )}
              </AnimatePresence>
            </div>
          </div>
          {phone && !preview && <PhoneBar page={collapsed} show={(page) => setCollapsed(page)} />}

          <ContextMenu />
          <CommandPalette />
          <Dialogs />
          <LibraryHost />
          {aiOn && <AiSettings />}

          {/* toasts */}
          <div className={cn('pointer-events-none fixed inset-x-0 z-[60] flex flex-col items-center gap-2 px-3', phone ? 'bottom-20' : 'bottom-5')}>
            <AnimatePresence initial={false}>
              {toasts.map((tv) => (
                <motion.div
                  key={tv.id}
                  layout
                  initial={{ opacity: 0, y: 16, scale: 0.96 }}
                  animate={{ opacity: 1, y: 0, scale: 1 }}
                  exit={{ opacity: 0, y: 8, scale: 0.96 }}
                  transition={{ duration: 0.28, ease }}
                  className="pointer-events-auto flex items-center gap-3 rounded-full border border-white/10 bg-[#1e2025]/95 py-2 pl-4 pr-2 text-[12.5px] text-ink-100 shadow-2xl shadow-black/50 backdrop-blur"
                >
                  {tv.text}
                  {tv.action ? (
                    <button
                      type="button"
                      onClick={() => {
                        tv.action?.run()
                        setToasts((x) => x.filter((y) => y.id !== tv.id))
                      }}
                      className="rounded-full bg-accent px-3 py-1 text-[12px] font-semibold text-white"
                    >
                      {tv.action.label}
                    </button>
                  ) : (
                    <button type="button" aria-label={t('Close')} onClick={() => setToasts((x) => x.filter((y) => y.id !== tv.id))} className={cn('grid size-6 place-items-center rounded-full text-ink-400 hover:text-white')}>
                      <X size={13} />
                    </button>
                  )}
                </motion.div>
              ))}
            </AnimatePresence>
          </div>
        </div>
        </AiProvider>
      </BuilderCtx.Provider>
    </MotionConfig>
  )
}
