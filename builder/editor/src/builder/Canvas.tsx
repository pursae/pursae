import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type DragEvent, type MouseEvent as ReactMouseEvent, type ReactNode, type PointerEvent as RPointerEvent } from 'react'
import { AnimatePresence, motion } from 'motion/react'
import { ArrowDown, ArrowUp, Copy, Eye, EyeOff, Files, GripHorizontal, LayoutGrid, LayoutTemplate, Pencil, Plus, Trash2, X } from 'lucide-react'
import { CORNERS, KINDS, isPinned, isSlot, createLayout, getBox, paletteVars } from './data'
import { LayoutPicker } from './LayoutPicker'
import { siteFontVars, useDocFonts } from './fonts'
import { DecorHandle, SectionBackground } from './Decor'
import { AiCursor } from './ai/AiCursor'
import { BoxBars, RENDERERS, containerFrameStyle, framePad, padY } from './sections'
import { SelectionOverlay } from './SelectionOverlay'
import { ElVisibility } from './ElVisibility'
import { insertBounds, useB } from './store'
import { motionAttrs, useSectionMotion } from './motion'
import type { Section } from './types'
import { Tip, cn, ease, spring } from './ui'
import { t } from './i18n'
import { elementsSeam } from './elementsSeam'
import { ClassStyle, LocalStyle } from './LocalStyle'
import { openLibrary } from './variants/libraryState'
import { hostTemplate } from './host'
import { ZoomBar } from './CanvasBars'
import { pickKey } from './picks'
import { STAGE_PAD, ScaleCtx, artboard, clampZoom, stepZoom, useScale } from './view'

/** A page of code sections is drawn by the host's element editor when it has one (elementsSeam). */
export function Canvas() {
  const b = useB()
  const seam = elementsSeam()
  if (!seam || !seam.handles(b.doc)) return <BuilderCanvas />
  return (
    <>
      <seam.Canvas />
      {!b.preview && <ZoomBar scale={null} />}
    </>
  )
}

function BuilderCanvas() {
  const b = useB()
  const scroller = useRef<HTMLDivElement>(null)
  const page = useRef<HTMLDivElement>(null)
  const { sections, site } = b.doc

  /* ---------- Artboard: the page at a screen's width, shown at a scale (patch 0051) ---------- */
  const [avail, setAvail] = useState({ w: 0, h: 0 })
  const [pageH, setPageH] = useState(0)
  useLayoutEffect(() => {
    const root = scroller.current
    const pg = page.current
    if (!root || !pg) return
    const measure = () => {
      setAvail((a) => (a.w === root.clientWidth && a.h === root.clientHeight ? a : { w: root.clientWidth, h: root.clientHeight }))
      setPageH(pg.offsetHeight)
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(root)
    ro.observe(pg)
    return () => ro.disconnect()
  }, [])
  const art = artboard(b.device, b.view, avail.w ? avail : { w: 1280, h: 800 }, pageH)
  const { framed } = art
  const k = art.scale
  // The width animates when the device changes, not while zooming or resizing the panel.
  const [settled, setSettled] = useState(b.device)
  useEffect(() => {
    const t = window.setTimeout(() => setSettled(b.device), 520)
    return () => window.clearTimeout(t)
  }, [b.device])
  const glide = settled !== b.device
  // Zooming keeps what is in the middle of the panel there.
  const lastK = useRef(k)
  useLayoutEffect(() => {
    const root = scroller.current
    const f = k / lastK.current
    lastK.current = k
    if (!root || f === 1) return
    root.scrollTop = (root.scrollTop + root.clientHeight / 2) * f - root.clientHeight / 2
    root.scrollLeft = (root.scrollLeft + root.clientWidth / 2) * f - root.clientWidth / 2
  }, [k])
  // Pinch, or Ctrl / Cmd + wheel; Cmd / Ctrl with + − 0.
  const { view, setView } = b
  const zoomRef = useRef({ k, view })
  zoomRef.current = { k, view }
  useEffect(() => {
    const root = scroller.current
    if (!root) return
    const wheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey) return
      e.preventDefault()
      const cur = zoomRef.current
      const next = clampZoom(cur.k * Math.exp(-Math.max(-40, Math.min(40, e.deltaY)) * 0.01))
      zoomRef.current = { ...cur, k: next }
      setView({ ...cur.view, zoom: Math.round(next * 1000) / 1000 })
    }
    const key = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey) || e.altKey || (e.target as HTMLElement | null)?.closest?.('[role="dialog"]')) return
      const cur = zoomRef.current
      const zoom = e.key === '0' ? 'fit' : e.key === '+' || e.key === '=' ? stepZoom(cur.k, 1) : e.key === '-' ? stepZoom(cur.k, -1) : null
      if (zoom === null) return
      e.preventDefault()
      setView({ ...cur.view, zoom })
    }
    root.addEventListener('wheel', wheel, { passive: false })
    window.addEventListener('keydown', key)
    return () => {
      root.removeEventListener('wheel', wheel)
      window.removeEventListener('keydown', key)
    }
  }, [setView])

  // Layers selected together are outlined on the page.
  useEffect(() => {
    const root = page.current
    if (!root || !b.picks.length || b.preview) return
    const nodes = b.picks.flatMap((p) => {
      const n = root.querySelector(p.el ? `[data-el="${pickKey(p).replace('|', ':')}"]` : `[data-section="${p.sectionId}"]`)
      return n ? [n] : []
    })
    nodes.forEach((n) => n.setAttribute('data-picked', ''))
    return () => nodes.forEach((n) => n.removeAttribute('data-picked'))
  }, [b.picks, b.doc, b.mode, b.device, b.preview])
  // Shift, Cmd or Ctrl + click on the page adds a layer to the selection, or takes it out.
  const onClickCapture = (e: ReactMouseEvent) => {
    if (b.preview || !(e.shiftKey || e.metaKey || e.ctrlKey)) return
    const at = e.target as HTMLElement
    if (at.closest('[data-editing], [data-ovl-avoid], .ovl, .sp-ui')) return
    const sectionId = at.closest('[data-section]')?.getAttribute('data-section')
    if (!sectionId) return
    e.preventDefault()
    e.stopPropagation()
    const de = at.closest('[data-el]')?.getAttribute('data-el')
    b.pick(de?.startsWith(`${sectionId}:`) ? { sectionId, el: de.slice(sectionId.length + 1) } : { sectionId })
  }

  // Scroll a section into view (offsetTop ignores in-flight layout transforms).
  useEffect(() => {
    if (!b.scrollReq || !scroller.current) return
    const root = scroller.current
    const el = root.querySelector<HTMLElement>(`[data-section="${b.scrollReq.id}"]`)
    if (!el) return
    const t = window.setTimeout(() => {
      let top = 0
      let node: HTMLElement | null = el
      let scale = zoomRef.current.k // inside the page: page px
      while (node && node !== root) {
        if (node === page.current) scale = 1
        top += node.offsetTop * scale
        node = node.offsetParent as HTMLElement | null
      }
      const visible = top >= root.scrollTop && top + Math.min(el.offsetHeight * zoomRef.current.k, 300) <= root.scrollTop + root.clientHeight
      if (!visible) root.scrollTo({ top: Math.max(0, top - 40), behavior: 'smooth' })
    }, 60)
    return () => window.clearTimeout(t)
  }, [b.scrollReq])

  useDocFonts(b.doc)
  const corner = CORNERS[site.corners]
  const pageVars = {
    '--brand': site.brand,
    '--r-card': `${corner.card}px`,
    '--r-btn': `${corner.btn}px`,
    ...siteFontVars(site),
  } as CSSProperties

  const visible = b.preview ? sections.filter((s) => !s.hidden && !s.style.hideOn.includes(b.device)) : sections

  const { max } = insertBounds(sections)
  // An empty page: one big "start here" block instead of a thin add bar (patch 0026).
  // A header or footer template in Basic mode has no page-section bar under it (Round F): its
  // panel's big button changes that part's design.
  const tplType = hostTemplate()?.type
  const partOnly = b.mode === 'basic' && (tplType === 'header' || tplType === 'footer') && sections.length > 0
  const zone = (i: number) =>
    b.picker?.index === i ? <PickerZone key="picker" /> : sections.length === 0 ? <EmptyPage key="add-zone" index={i} /> : partOnly ? null : <AddZone key="add-zone" index={i} />
  const nodes: ReactNode[] = []
  visible.forEach((s, i) => {
    const idx = sections.indexOf(s)
    if (!b.preview && idx === max) nodes.push(zone(max))
    else if (!b.preview && b.picker?.index === idx) nodes.push(<PickerZone key="picker" />)
    nodes.push(<Frame key={s.id} s={s} index={idx} isLast={i === visible.length - 1} />)
  })
  if (!b.preview && max >= sections.length) nodes.push(zone(max))

  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    if (b.dragging) b.add(b.dragging, b.drop ?? insertBounds(sections).max)
    b.setDragging(null)
    b.setDrop(null)
  }

  return (
    <div className="relative min-w-0 flex-1 overflow-hidden bg-ink-950">
      <div
        ref={scroller}
        className={cn('scroll-thin absolute inset-0 overflow-auto', framed ? 'dots-bg pt-12 pb-20' : 'p-0')}
        onClick={() => !b.preview && b.select(null)}
        onDragOver={(e) => b.dragging && e.preventDefault()}
        onDrop={onDrop}
      >
        <AnimatePresence>
          {framed && (
            <motion.div
              initial={{ opacity: 0, y: 6 }}
              animate={{ opacity: 1, y: 0 }}
              exit={{ opacity: 0 }}
              className="absolute left-0 right-0 top-4 text-center text-[11.5px] font-medium text-ink-400"
            >
              {b.device === 'tablet' ? 'Tablet · 820 px' : b.device === 'mobile' ? t('Mobile · 400 px') : art.height ? `${art.width} × ${art.height}` : `${art.width} px`}
            </motion.div>
          )}
        </AnimatePresence>
        <div className={cn('relative mx-auto', glide && 'transition-[width] duration-500 ease-soft')} style={{ width: art.width * k, height: k === 1 ? undefined : pageH * k, ...(b.device === 'desktop' ? {} : { marginInline: `max(${STAGE_PAD}px, calc((100% - ${art.width * k}px) / 2))` }) }}>
        <ScaleCtx.Provider value={k}>
        <div
          ref={page}
          className={cn(
            'cv @container relative bg-white ease-soft',
            glide ? 'transition-[width,transform,border-radius,box-shadow] duration-500' : 'transition-[border-radius,box-shadow] duration-500',
            framed ? 'overflow-hidden shadow-[0_0_0_1px_rgba(255,255,255,.08),0_30px_80px_-20px_rgba(0,0,0,.7)]' : '',
            framed && b.device !== 'desktop' && 'rounded-[18px]',
          )}
          style={{
            ...pageVars,
            width: art.width,
            minHeight: framed ? art.height : Math.max(avail.h / k, art.height ?? 0),
            ...(k === 1 ? {} : { transform: `scale(${k})`, transformOrigin: '0 0' }),
            // Editor controls drawn inside the page keep their size on screen.
            ['--uz' as string]: Math.min(2.5, Math.max(0.5, 1 / k)),
          }}
          onClickCapture={onClickCapture}
          data-mode={b.mode}
          data-preview={String(b.preview)}
          onClick={(e) => e.stopPropagation()}
        >
          <AnimatePresence initial={false} mode="popLayout">
            {nodes}
          </AnimatePresence>
          <ElVisibility sections={sections} />
          {b.mode !== 'ai' && <SelectionOverlay page={page} />}
          <AiCursor page={page} />
          {!b.preview && art.height && pageH > art.height + 8 && (
            <div aria-hidden className="pointer-events-none absolute inset-x-0 z-[6] border-t border-dashed border-[#3d63f5]/60" style={{ top: art.height }}>
              <span className="ui-k absolute right-2 top-1 rounded-full bg-[#3d63f5]/90 px-2 py-0.5 text-[10px] font-semibold text-white">{t('First screen ends here · {v} px', { v: art.height })}</span>
            </div>
          )}
        </div>
        </ScaleCtx.Provider>
        </div>
      </div>
      {!b.preview && <ZoomBar scale={k} />}
    </div>
  )
}

function Frame({ s, index, isLast }: { s: Section; index: number; isLast: boolean }) {
  const b = useB()
  const R = RENDERERS[s.kind]
  const def = KINDS[s.kind]
  const selected = b.selection?.sectionId === s.id
  const sectionOnly = selected && !b.selection?.el
  const hint = b.hoverSection === s.id && !selected
  const hiddenHere = s.style.hideOn.includes(b.device)
  const Icon = def.icon
  const { min, max } = insertBounds(b.doc.sections)
  const content = useRef<HTMLDivElement>(null)
  useSectionMotion(content, s, b.preview)

  const onDragOver = (e: DragEvent) => {
    if (!b.dragging) return
    e.preventDefault()
    e.stopPropagation()
    const r = e.currentTarget.getBoundingClientRect()
    const i = Math.max(min, Math.min(max, e.clientY < r.top + r.height / 2 ? index : index + 1))
    if (b.drop !== i) b.setDrop(i)
  }

  return (
    <motion.section
      layout="position"
      layoutDependency={b.history.sv}
      id={s.style.cssId || undefined}
      data-section={s.id}
      data-selected={selected || undefined}
      data-hint={hint || undefined}
      {...motionAttrs(s, b.preview)}
      initial={{ opacity: 0, y: 28 }}
      animate={{ opacity: 1, y: 0 }}
      exit={{ opacity: 0, scale: 0.97, transition: { duration: 0.22 } }}
      transition={{ duration: 0.45, ease, layout: spring }}
      className="sf"
      style={{ ...paletteVars(s.style.palette, b.doc.site.brand, s.style.bg), background: 'var(--bg)', color: 'var(--fg)', ...containerFrameStyle(s) }}
      onClick={(e) => {
        if (b.preview) return
        e.stopPropagation()
        b.select({ sectionId: s.id })
      }}
      onDragOver={onDragOver}
      onContextMenu={(e) => {
        if (b.preview) return
        e.preventDefault()
        e.stopPropagation()
        // Nested containers carry their own data-section; the innermost one is the target.
        const host = (e.target as HTMLElement).closest('[data-section]')?.getAttribute('data-section') ?? s.id
        const de = (e.target as HTMLElement).closest('[data-el]')?.getAttribute('data-el')
        const el = de && de.startsWith(`${host}:`) ? de.slice(host.length + 1) : undefined
        b.select({ sectionId: host, el })
        b.setMenu({ x: e.clientX, y: e.clientY, sectionId: host, el })
      }}
    >
      {s.style.css && <style>{s.style.css.replace(/\bselector\b/g, `[data-section="${s.id}"]`)}</style>}
      {s.cls && <ClassStyle s={s} />}
      {s.local && <LocalStyle s={s} />}
      {!s.hidden && !isSlot(s.kind) && <SectionBackground s={s} />}
      {s.hidden ? (
        <div className="stripes flex h-12 items-center justify-between bg-[#1b1c20] px-5 text-[12.5px] text-ink-300">
          <span className="flex items-center gap-2">
            <EyeOff size={14} /> <b className="font-semibold text-ink-100">{s.name}</b> {t('hidden · visitors do not see this section')}
          </span>
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation()
              b.dispatch({ type: 'toggleHidden', id: s.id })
            }}
            className="flex items-center gap-1.5 rounded-md bg-white/10 px-2.5 py-1 font-medium text-ink-100 hover:bg-white/15"
          >
            <Eye size={13} /> {t('Show')}
          </button>
        </div>
      ) : (
        <motion.div
          key={b.preview ? 'live' : 'edit'}
          ref={content}
          className={cn('relative z-[1] transition-opacity duration-300', hiddenHere && !b.preview && 'opacity-30')}
          style={framePad(s)}
        >
          <R s={s} />
        </motion.div>
      )}

      {!b.preview && hiddenHere && !s.hidden && (
        <div className="pointer-events-none absolute inset-0 z-10 grid place-items-center">
          <span className="rounded-full bg-black/75 px-3 py-1.5 text-[12px] font-medium text-white">{t('Hidden on this device')}</span>
        </div>
      )}

      {!b.preview && sectionOnly && b.boxHint === 'margin' && <BoxBars v={getBox(s).margin} outside />}
      {!b.preview && !s.hidden && b.mode !== 'ai' && !isSlot(s.kind) && <SpacingOverlay s={s} selected={selected} />}
      {!b.preview && sectionOnly && !s.hidden && b.mode !== 'ai' && !isSlot(s.kind) && <DecorHandle s={s} />}

      {!b.preview && (
        <>
          {/* section label */}
          <div className="sf-ui absolute left-0 top-0 z-20" data-ovl-avoid>
            <span
              className={cn('flex items-center gap-1.5 text-[11px] font-semibold', b.mode === 'basic' ? 'm-2 rounded-full px-2.5 py-1' : 'rounded-br-md px-2 py-[3px]')}
              style={{ background: 'var(--ov)', color: 'var(--ov-ink)' }}
            >
              <Icon size={12} strokeWidth={2.2} />
              {b.mode === 'studio' ? t('Container · {name}', { name: s.name }) : s.name}
            </span>
          </div>

          {/* basic: add-between button */}
          {b.mode === 'basic' && !isLast && index + 1 >= min && index + 1 <= max && (
            <div className="sf-ui absolute -bottom-[15px] left-1/2 z-30 -translate-x-1/2" data-ovl-avoid>
              <button
                type="button"
                onClick={(e) => {
                  e.stopPropagation()
                  b.setInsertAt(index + 1)
                  b.setBasicView('add')
                }}
                className="flex h-[30px] items-center gap-1.5 rounded-full bg-accent pl-2.5 pr-3.5 text-[12px] font-semibold text-white shadow-lg shadow-black/30 transition-transform hover:scale-105"
              >
                <Plus size={14} strokeWidth={2.5} /> {t('Add section')}
              </button>
            </div>
          )}

          <AnimatePresence>
            {sectionOnly && b.mode !== 'ai' && !isSlot(s.kind) && (b.mode === 'basic' ? <BasicToolbar key="bt" s={s} /> : <StudioTab key="st" s={s} index={index} />)}
          </AnimatePresence>

          {b.dragging && (b.drop === index || (b.drop === index + 1 && isLast)) && (
            <motion.div
              layoutId="drop-line"
              className={cn('pointer-events-none absolute inset-x-0 z-40 h-1 bg-accent', b.drop === index ? '-top-0.5' : '-bottom-0.5')}
              transition={spring}
            >
              <span className="absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 rounded-full bg-accent px-3 py-1 text-[11.5px] font-semibold text-white shadow-lg">
                {t('Drop here')}
              </span>
            </motion.div>
          )}
        </>
      )}
    </motion.section>
  )
}

function ToolBtn({ icon: I, label, onClick, danger }: { icon: typeof Plus; label: string; onClick: () => void; danger?: boolean }) {
  return (
    <Tip label={label}>
      <button
        type="button"
        aria-label={label}
        onClick={(e) => {
          e.stopPropagation()
          onClick()
        }}
        className={cn('grid size-8 place-items-center rounded-full text-ink-200 transition-colors', danger ? 'hover:bg-red-500/20 hover:text-red-300' : 'hover:bg-white/10 hover:text-white')}
      >
        <I size={15} strokeWidth={1.9} />
      </button>
    </Tip>
  )
}

function BasicToolbar({ s }: { s: Section }) {
  const b = useB()
  const pinned = isPinned(s.kind)
  return (
    <motion.div
      initial={{ opacity: 0, y: -6, scale: 0.96 }}
      animate={{ opacity: 1, y: 0, scale: 1 }}
      exit={{ opacity: 0, y: -6, scale: 0.96 }}
      transition={spring}
      className="absolute right-3 top-3 z-30 ui-k flex items-center gap-0.5 rounded-full border border-white/10 bg-[#1b1c20]/95 p-1 shadow-xl shadow-black/30 backdrop-blur"
      data-ovl-avoid
      onClick={(e) => e.stopPropagation()}
    >
      <button
        type="button"
        onClick={() => b.setBasicView('editor')}
        className="flex h-8 items-center gap-1.5 rounded-full bg-accent px-3 text-[12px] font-semibold text-white"
      >
        <Pencil size={13} strokeWidth={2.2} /> {t('Edit')}
      </button>
      {!pinned && (
        <>
          <ToolBtn icon={ArrowUp} label={t('Move up')} onClick={() => b.dispatch({ type: 'move', id: s.id, dir: -1 })} />
          <ToolBtn icon={ArrowDown} label={t('Move down')} onClick={() => b.dispatch({ type: 'move', id: s.id, dir: 1 })} />
          <ToolBtn icon={Copy} label={t('Duplicate')} onClick={() => b.dispatch({ type: 'duplicate', id: s.id })} />
        </>
      )}
      <ToolBtn icon={s.hidden ? Eye : EyeOff} label={s.hidden ? t('Show') : t('Hide')} onClick={() => b.dispatch({ type: 'toggleHidden', id: s.id })} />
      {!pinned && <ToolBtn icon={Trash2} label={t('Delete')} danger onClick={() => b.remove(s.id)} />}
    </motion.div>
  )
}

function StudioTab({ s, index }: { s: Section; index: number }) {
  const b = useB()
  return (
    <motion.div
      initial={{ opacity: 0, y: -4 }}
      animate={{ opacity: 1, y: 0 }}
      exit={{ opacity: 0, y: -4 }}
      transition={{ duration: 0.16 }}
      className="ui-k absolute left-1/2 top-0 z-30 flex -translate-x-1/2 items-center gap-px overflow-hidden rounded-b-[7px] text-[#0b1030]"
      style={{ background: 'color-mix(in srgb, var(--ov) 70%, #c7d5ff)' }}
      data-ovl-avoid
      onClick={(e) => e.stopPropagation()}
    >
      {[
        { i: Plus, l: t('Add a container below'), f: () => b.setPicker({ index: index + 1, step: 'type' }) },
        { i: GripHorizontal, l: t('Edit container'), f: () => b.select({ sectionId: s.id }) },
        { i: X, l: t('Delete'), f: () => b.remove(s.id) },
      ].map(({ i: I, l, f }) => (
        <Tip key={l} label={l}>
          <button type="button" aria-label={l} onClick={f} className="grid h-6 w-8 place-items-center hover:bg-white/30">
            <I size={13} strokeWidth={2.2} />
          </button>
        </Tip>
      ))}
    </motion.div>
  )
}

/* ---------- Elementor-style add zones ---------- */
function AddZone({ index }: { index: number }) {
  const b = useB()
  const active = !!b.dragging && b.drop === index
  return (
    <motion.div
      layout="position"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      className="bg-white px-6 py-8"
      onClick={(e) => e.stopPropagation()}
      onDragOver={(e) => {
        if (!b.dragging) return
        e.preventDefault()
        e.stopPropagation()
        if (b.drop !== index) b.setDrop(index)
      }}
    >
      <div className={cn('ui-k mx-auto flex h-[132px] max-w-[1100px] flex-col items-center justify-center gap-3 rounded-2xl border-2 border-dashed transition-colors duration-200', active ? 'border-[#3d63f5] bg-[#3d63f5]/[0.06]' : 'border-[#d3d6dc] hover:border-[#b5bac3]')}>
        <div className="flex gap-2">
          <Tip label={t('New container · Flexbox / Grid')}>
            <button
              type="button"
              aria-label={t('New container')}
              onClick={() => b.setPicker({ index, step: 'type' })}
              className="grid size-10 place-items-center rounded-full bg-[#3d63f5] text-white shadow-md shadow-[#3d63f5]/30 transition-transform hover:scale-110"
            >
              <Plus size={19} strokeWidth={2.4} />
            </button>
          </Tip>
          <Tip label={t('Ready-made sections')}>
            <button
              type="button"
              aria-label={t('Ready-made sections')}
              onClick={() => {
                if (b.mode === 'basic') {
                  b.setInsertAt(index)
                  b.setBasicView('add')
                } else {
                  b.select(null)
                  b.setStudioTab('components')
                }
              }}
              className="grid size-10 place-items-center rounded-full bg-[#50555c] text-white transition-transform hover:scale-110"
            >
              <LayoutTemplate size={17} />
            </button>
          </Tip>
        </div>
        <span className="text-[13px] text-[#6b7079]">{active ? t('Drop here') : t('Click to add a new container, or drag a widget here')}</span>
      </div>
    </motion.div>
  )
}

/** The empty page's start block: a new section, a ready-made section or a whole design (patch 0026). */
function EmptyPage({ index }: { index: number }) {
  const b = useB()
  const active = !!b.dragging && b.drop === index
  const readyMade = () => {
    if (b.mode === 'basic') {
      b.setInsertAt(index)
      b.setBasicView('add')
    } else {
      b.select(null)
      b.setStudioTab('components')
    }
  }
  const choices = [
    { key: 'ready', icon: LayoutTemplate, title: t('Add a ready-made section'), text: t('A heading with a picture, features, prices, contact… Pick one and change its words.'), run: readyMade, primary: true },
    { key: 'design', icon: LayoutGrid, title: t('Choose a design'), text: t('Headers, heroes, footers and whole page parts with a preview.'), run: () => openLibrary({ mode: 'add', index }) },
    ...(hostTemplate() ? [] : [{ key: 'page', icon: Files, title: t('Start from a ready-made page'), text: t('About, services, prices, contact, FAQ… A whole page to change to your own.'), run: () => openLibrary({ mode: 'add', index, view: 'pages' }) }]),
    { key: 'empty', icon: Plus, title: t('Start with an empty box'), text: t('Build the section yourself: put headings, text, pictures and buttons in it.'), run: () => b.setPicker({ index, step: 'type' }) },
  ]
  return (
    <motion.div
      layout="position"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      data-empty-page=""
      className="bg-white px-6 py-16"
      onClick={(e) => e.stopPropagation()}
      onDragOver={(e) => {
        if (!b.dragging) return
        e.preventDefault()
        e.stopPropagation()
        if (b.drop !== index) b.setDrop(index)
      }}
    >
      <div className={cn('mx-auto flex min-h-[52vh] max-w-[960px] flex-col items-center justify-center gap-8 border-2 border-dashed px-6 py-12 text-center transition-colors duration-200', active ? 'border-[#3d63f5] bg-[#3d63f5]/[0.06]' : 'border-[#d3d6dc]')}>
        <div>
          <h2 className="text-[26px] font-semibold tracking-[-0.01em] text-[#16171a]">{active ? t('Drop here') : t('This page is empty')}</h2>
          <p className="mx-auto mt-2 max-w-[520px] text-[15px] leading-relaxed text-[#50575e]">{t('Start with a ready-made section and change its words and pictures, or build your own.')}</p>
        </div>
        <div className={cn('grid w-full gap-3', choices.length > 3 ? '@2xl:grid-cols-2 @5xl:grid-cols-4' : '@2xl:grid-cols-3')}>
          {choices.map((c) => (
            <button
              key={c.key}
              type="button"
              data-empty-choice={c.key}
              onClick={c.run}
              className={cn(
                'flex flex-col items-start gap-2 border p-5 text-left transition-colors',
                c.primary ? 'border-[#3d63f5] bg-[#3d63f5] text-white hover:bg-[#2f53e0]' : 'border-[#d3d6dc] bg-white text-[#16171a] hover:border-[#3d63f5]',
              )}
            >
              <c.icon size={22} />
              <span className="text-[15.5px] font-semibold">{c.title}</span>
              <span className={cn('text-[13px] leading-snug', c.primary ? 'text-white/85' : 'text-[#6b7079]')}>{c.text}</span>
            </button>
          ))}
        </div>
      </div>
    </motion.div>
  )
}

function PickerZone() {
  const b = useB()
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const t = window.setTimeout(() => ref.current?.scrollIntoView({ block: 'center', behavior: 'smooth' }), 120)
    return () => window.clearTimeout(t)
  }, [b.picker?.index])
  if (!b.picker) return null
  const { index, step } = b.picker
  return (
    <motion.div
      ref={ref}
      layout="position"
      initial={{ opacity: 0, y: 12 }}
      animate={{ opacity: 1, y: 0 }}
      exit={{ opacity: 0, scale: 0.98 }}
      transition={{ duration: 0.32, ease }}
      className="relative z-20 bg-white px-6 py-6"
      onClick={(e) => e.stopPropagation()}
    >
      <div className="relative mx-auto max-w-[1100px] rounded-2xl border-2 border-dashed border-[#c9cdd4] bg-[#f3f4f6] px-6 py-8">
        <button type="button" aria-label={t('Close')} title={t('Close · Esc')} onClick={() => b.setPicker(null)} className="absolute right-3 top-3 z-10 grid size-8 place-items-center rounded-full text-[#6b7079] outline-none transition-colors hover:bg-black/[0.06] hover:text-[#2b2f36] focus-visible:ring-2 focus-visible:ring-accent">
          <X size={16} />
        </button>
        <LayoutPicker
          key={`${index}-${step}`}
          tone="light"
          initialStep={step}
          widthChoice
          onPick={(type, structure, width) => {
            const label = type === 'grid' ? t('Grid container') : t('Flexbox container')
            b.add({ kind: 'layout', label, section: createLayout(type, structure, { width }) }, index)
            b.setPicker(null)
          }}
        />
      </div>
    </motion.div>
  )
}

/* ---------- Hover spacing hints: padding / margin of an unselected section, draggable (SelectionOverlay takes over once selected) ---------- */
type Which = 'pt' | 'pb' | 'mt' | 'mb'

function SpacingOverlay({ s, selected }: { s: Section; selected: boolean }) {
  const b = useB()
  const bx = getBox(s)
  const studio = b.mode === 'studio'
  const [live, setLive] = useState<Which | null>(null)
  const k = useScale()

  const startDrag = (e: RPointerEvent, which: Which) => {
    e.preventDefault()
    e.stopPropagation()
    if (!selected) b.select({ sectionId: s.id })
    const y0 = e.clientY
    // clientY is in screen px, the spacing in page px.
    const base = getBox(s)
    const start = which === 'pt' ? base.padding.t : which === 'pb' ? base.padding.b : which === 'mt' ? base.margin.t : base.margin.b
    const dir = which === 'mt' ? -1 : 1
    setLive(which)
    document.body.style.cursor = 'ns-resize'
    const move = (ev: PointerEvent) => {
      const step = ev.shiftKey ? 1 : 4
      const v = Math.max(0, Math.min(400, Math.round((start + ((ev.clientY - y0) / k) * dir) / step) * step))
      const patch =
        which === 'pt'
          ? { padding: { ...base.padding, t: v } }
          : which === 'pb'
            ? { padding: { ...base.padding, b: v } }
            : which === 'mt'
              ? { margin: { ...base.margin, t: v } }
              : { margin: { ...base.margin, b: v } }
      b.dispatch({ type: 'box', id: s.id, patch, key: `drag-${which}` })
    }
    const up = () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      document.body.style.cursor = ''
      setLive(null)
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
  }

  const zones: { which: Which; value: number; label: string; margin: boolean; top: boolean }[] = [
    { which: 'pt', value: bx.padding.t, label: studio ? 'padding-top' : t('Top spacing'), margin: false, top: true },
    { which: 'pb', value: bx.padding.b, label: studio ? 'padding-bottom' : t('Bottom spacing'), margin: false, top: false },
    ...(studio
      ? [
          { which: 'mt' as Which, value: bx.margin.t, label: 'margin-top', margin: true, top: true },
          { which: 'mb' as Which, value: bx.margin.b, label: 'margin-bottom', margin: true, top: false },
        ]
      : []),
  ]

  if (selected && !live) return null
  return (
    <div className={cn('sp-ui pointer-events-none absolute inset-0 z-[18]', live && 'is-on')}>
      {zones.map((z) => {
        if (live ? z.which !== live : z.value === 0) return null
        const size = z.margin ? `${z.value}px` : padY(z.value)
        const pos: CSSProperties = z.margin
          ? z.top
            ? { top: `calc(-1 * ${size})`, height: size }
            : { bottom: `calc(-1 * ${size})`, height: size }
          : z.top
            ? { top: 0, height: size }
            : { bottom: 0, height: size }
        const rgb = z.margin ? '240 132 44' : '38 166 92'
        const crowded = z.value < 64 // keep clear of the toolbar / "+ Bölüm ekle" button
        const offset = z.margin ? 150 : 0
        return (
          <div
            key={z.which}
            className="absolute inset-x-0"
            style={{
              ...pos,
              background: `repeating-linear-gradient(-45deg, rgb(${rgb} / .14) 0 5px, rgb(${rgb} / .04) 5px 10px)`,
              [z.top === !z.margin ? 'borderBottom' : 'borderTop']: z.value ? `1px dashed rgb(${rgb} / .5)` : undefined,
            }}
          >
            <button
              type="button"
              onPointerDown={(e) => startDrag(e, z.which)}
              onClick={(e) => e.stopPropagation()}
              title={t('Drag to change · Shift for 1px steps')}
              className={cn(
                'sp-h ui-k absolute top-1/2 flex h-4 -translate-x-1/2 -translate-y-1/2 cursor-ns-resize items-center gap-1 whitespace-nowrap rounded-full px-1.5 text-[10px] font-semibold leading-none text-white shadow-[0_1px_3px_rgb(0_0_0/.28)] ring-1 ring-black/10 transition-transform hover:scale-105',
                live === z.which && 'scale-105 ring-2 ring-white/80',
              )}
              style={{ left: `calc(50% + ${offset + (crowded ? (z.top ? 170 : -170) : 0)}px)`, background: `rgb(${rgb} / .9)` }}
            >
              <span>↕</span>
              {z.label} · {z.value}
              {studio && 'px'}
            </button>
          </div>
        )
      })}
    </div>
  )
}

