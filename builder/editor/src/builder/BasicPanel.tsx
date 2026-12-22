import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { AnimatePresence, Reorder, motion, useDragControls } from 'motion/react'
import {
  AlignCenter,
  AlignLeft,
  ArrowDown,
  ArrowLeft,
  ArrowUp,
  Check,
  ChevronRight,
  Copy,
  Eye,
  EyeOff,
  GripVertical,
  Heading,
  Image as ImageIcon,
  Images,
  LoaderCircle,
  Pilcrow,
  RectangleHorizontal,
  SquareDashed,
  Lightbulb,
  Bookmark,
  CircleCheck,
  Circle,
  Sparkles,
  Lock,
  Play,
  Plus,
  Trash2,
  Upload,
  X,
  MousePointer2,
  LayoutTemplate,
} from 'lucide-react'
import { StructureChooser } from './LayoutPicker'
import { LinkField } from './LinkField'
import { RichField, richKind } from './RichText'
import { isRich } from './rich'
import { DecorPicker, ShapePicker } from './ContainerInspector'
import { BRANDS, CORNERS, FLEX_STRUCTURES, FEATURE_ICONS, GRID_CAPS, IMAGES, KINDS, isPinned, isSlot, POSITIONED_DECOR, createLayout, fieldKind, findSection, getBg, getBox, getGrid, PALETTES, TEMPLATES, getValue, palette, sectionSummary, sized, MAX_CELLS } from './data'
import { getHost, hostTemplate, type MediaAsset } from './host'
import { useB, type BasicView } from './store'
import { allPicks } from './picks'
import { entranceLabel, getMotion, motionPatch, replayMotion } from './motion'
import { FontPresetGrid } from './TypographyControls'
import { DesignPicker, LibraryButton } from './variants/VariantControls'
import { FormPanels } from './variants/FormBuilder'
import type { CellType, CornerId, DocState, Payload, Section, SectionKind } from './types'
import { Segmented, Toggle, cn, ease, spring } from './ui'
import { t } from './i18n'
import { elementsSeam } from './elementsSeam'
import { starterName } from './dynamic/starters'
import { openLibrary } from './variants/libraryState'
import { currentVariant } from './variants/index'

const DEPTH: Record<BasicView, number> = { list: 0, design: 0, editor: 1, add: 1 }

export function BasicPanel() {
  const b = useB()
  const prev = useRef(b.basicView)
  const dir = DEPTH[b.basicView] >= DEPTH[prev.current] ? 1 : -1
  useEffect(() => {
    prev.current = b.basicView
  }, [b.basicView])

  const section = findSection(b.doc, b.selection?.sectionId)
  const view = b.basicView === 'editor' && !section ? 'list' : b.basicView
  const tab = view === 'design' ? 'design' : 'sections'

  return (
    <div className="flex h-full flex-col">
      <div className="shrink-0 px-5 pb-4 pt-5">
        <h2 className="text-[17px] font-semibold tracking-[-0.01em] text-ink-100">{t('Edit your page')}</h2>
        <p className="mt-1 text-[13px] leading-snug text-ink-400">{t('Click a section and change its text. That\'s all there is to it.')}</p>
        <Segmented
          id="basic-tab"
          size="lg"
          className="mt-4"
          value={tab}
          onChange={(v) => b.setBasicView(v === 'design' ? 'design' : section ? 'editor' : 'list')}
          options={[
            { value: 'sections', label: t('Sections') },
            { value: 'design', label: t('Design') },
          ]}
        />
      </div>
      <div className="relative min-h-0 flex-1 overflow-hidden">
        <AnimatePresence initial={false} custom={dir}>
          <motion.div
            key={view === 'editor' ? `editor-${section?.id}` : view}
            custom={dir}
            variants={{
              enter: (d: number) => ({ x: d * 36, opacity: 0 }),
              center: { x: 0, opacity: 1 },
              exit: (d: number) => ({ x: d * -36, opacity: 0 }),
            }}
            initial="enter"
            animate="center"
            exit="exit"
            transition={{ duration: 0.3, ease }}
            className="scroll-thin absolute inset-0 overflow-y-auto"
          >
            {view === 'list' && <SectionList />}
            {view === 'editor' && section && <SectionEditor s={section} />}
            {view === 'add' && <AddSection />}
            {view === 'design' && <DesignTab />}
          </motion.div>
        </AnimatePresence>
      </div>
    </div>
  )
}

/* ---------- List ---------- */
function Thumb({ s, size = 38 }: { s: Section; size?: number }) {
  const { doc } = useB()
  const p = palette(s.style.palette, doc.site.brand)
  const Icon = KINDS[s.kind].icon
  const icon = (
    <span
      className="grid shrink-0 place-items-center rounded-[10px] ring-1 ring-inset ring-white/10 transition-colors duration-300"
      style={{ width: size, height: size, background: s.style.bg || p.bg, color: p.fg }}
    >
      <Icon size={size * 0.45} strokeWidth={1.8} />
    </span>
  )
  // A code section of a page the host draws: a small snapshot of the section itself (the kind icon until it is there).
  const seam = elementsSeam()
  const HostThumb = s.kind === 'code' && seam?.Thumb && seam.handles(doc) ? seam.Thumb : null
  return HostThumb ? <HostThumb s={s} size={size} fallback={icon} /> : icon
}

/** The host's name and line for a code section of a page its element editor draws (elementsSeam). */
function hostSummary(doc: DocState, s: Section) {
  const seam = elementsSeam()
  return s.kind === 'code' && seam?.summary && seam.handles(doc) ? seam.summary(s) : null
}

/* Basic mode speaks plainly (patch 0031): containers are "boxes", side by side or one under another. */
const LAYOUT_NAMES = new Set([t('Flexbox container'), t('Grid container'), t('Inner flexbox'), t('Inner grid')])
function plainName(s: Section): string {
  if (s.kind !== 'layout' || !LAYOUT_NAMES.has(s.name)) return starterName(s.name)
  if (s.content.type === 'grid') return t('Box grid')
  return s.content.structure === 'col' ? t('Boxes, one under another') : t('Boxes side by side')
}
function plainSummary(s: Section): string {
  if (s.kind !== 'layout') return sectionSummary(s)
  return t('{count} of {count2} boxes filled', { count: s.items.filter((i) => i.title).length, count2: s.items.length })
}

/** A three-step welcome, once per browser (patch 0031). */
const TOUR_KEY = 'wb.basicTour'
function BasicTour() {
  const b = useB()
  const [step, setStep] = useState(() => {
    try {
      return localStorage.getItem(TOUR_KEY) ? -1 : 0
    } catch {
      return -1
    }
  })
  if (step < 0) return null
  const done = () => {
    try {
      localStorage.setItem(TOUR_KEY, '1')
    } catch {
      /* private mode: the tour shows again next time */
    }
    setStep(-1)
  }
  const steps = [
    { icon: MousePointer2, title: t('1. Change the texts'), text: t('Double-click any text on the page and type over it. Click a picture to change it.') },
    { icon: LayoutTemplate, title: t('2. Add ready sections'), text: t('Use the big "Add a ready section" button: pick a design, it is added with sample text you can change.') },
    { icon: Eye, title: t('3. Preview and publish'), text: t('Check how it looks with the eye button at the top, then press Publish. You can change everything later.') },
  ]
  const cur = steps[step]
  const Icon = cur.icon
  return (
    <div data-wb-tour={step + 1} role="dialog" aria-label={t('Quick tour')} className="mx-2 mb-3 rounded-xl bg-accent/[0.1] p-3.5 ring-1 ring-accent/40">
      <div className="flex items-start gap-3">
        <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-accent/25 text-white">
          <Icon size={16} />
        </span>
        <div className="min-w-0 flex-1">
          <div className="text-[13.5px] font-semibold text-white">{cur.title}</div>
          <p className="mt-1 text-[12.5px] leading-relaxed text-ink-200">{cur.text}</p>
        </div>
        <button type="button" onClick={done} aria-label={t('Close the tour')} className="text-ink-400 hover:text-white">
          <X size={14} />
        </button>
      </div>
      <div className="mt-3 flex items-center justify-between">
        <span className="flex gap-1.5" aria-hidden>
          {steps.map((_, i) => (
            <span key={i} className={cn('size-1.5 rounded-full', i === step ? 'bg-white' : 'bg-white/25')} />
          ))}
        </span>
        <span className="flex gap-2">
          {step === 1 && (
            <button type="button" onClick={() => { b.setInsertAt(null); b.setBasicView('add') }} className="h-7 rounded-md px-2.5 text-[12px] font-medium text-ink-100 ring-1 ring-white/20 hover:bg-white/10">
              {t('Show me')}
            </button>
          )}
          <button type="button" onClick={() => (step === steps.length - 1 ? done() : setStep(step + 1))} className="h-7 rounded-md bg-accent px-3 text-[12px] font-semibold text-white">
            {step === steps.length - 1 ? t('Got it') : t('Next')}
          </button>
        </span>
      </div>
    </div>
  )
}

function Row({ s, dragHandle }: { s: Section; dragHandle?: ReactNode }) {
  const b = useB()
  const pinned = isPinned(s.kind)
  const sum = hostSummary(b.doc, s)
  return (
    <div
      onMouseEnter={() => b.setHoverSection(s.id)}
      onMouseLeave={() => b.setHoverSection(null)}
      onClick={(e) => {
        if (e.shiftKey || e.metaKey || e.ctrlKey) b.pick({ sectionId: s.id }, e.shiftKey ? 'range' : 'toggle', allPicks(b.doc))
        else b.select({ sectionId: s.id }, { scroll: true })
      }}
      className={cn(
        'group relative flex select-none cursor-pointer items-center gap-3 rounded-xl px-2.5 py-2 transition-colors',
        b.selection?.sectionId === s.id || b.picks.some((p) => p.sectionId === s.id) ? 'bg-accent/12 ring-1 ring-accent/50' : 'hover:bg-white/[0.04]',
      )}
    >
      <span className="w-3.5 shrink-0 text-ink-500">{pinned ? <Lock size={12} className="opacity-60" /> : dragHandle}</span>
      <span className={cn('transition-opacity', s.hidden && 'opacity-40')}>
        <Thumb s={s} />
      </span>
      <span className={cn('min-w-0 flex-1 transition-opacity', s.hidden && 'opacity-50')}>
        <span className="block truncate text-[14px] font-medium text-ink-100">{sum ? sum.title : plainName(s)}</span>
        <span className="block truncate text-[12px] text-ink-400">{s.hidden ? t('Hidden') : sum ? (sum.sub ?? '') : plainSummary(s)}</span>
      </span>
      <button
        type="button"
        aria-label={s.hidden ? t('Show') : t('Hide')}
        hidden={isSlot(s.kind)}
        onClick={(e) => {
          e.stopPropagation()
          b.dispatch({ type: 'toggleHidden', id: s.id })
        }}
        className={cn('grid size-8 place-items-center rounded-lg text-ink-400 transition hover:bg-white/10 hover:text-ink-100', s.hidden ? 'opacity-100' : 'opacity-0 group-hover:opacity-100')}
      >
        {s.hidden ? <EyeOff size={15} /> : <Eye size={15} />}
      </button>
      <ChevronRight size={16} className="shrink-0 text-ink-500" />
    </div>
  )
}

function DraggableRow({ s }: { s: Section }) {
  const controls = useDragControls()
  return (
    <Reorder.Item value={s.id} dragListener={false} dragControls={controls} className="relative" whileDrag={{ scale: 1.02, zIndex: 10 }}>
      <Row
        s={s}
        dragHandle={
          <span
            onPointerDown={(e) => {
              e.preventDefault()
              controls.start(e)
            }}
            onClick={(e) => e.stopPropagation()}
            className="grid h-8 cursor-grab touch-none place-items-center opacity-0 transition-opacity group-hover:opacity-100 active:cursor-grabbing"
          >
            <GripVertical size={14} />
          </span>
        }
      />
    </Reorder.Item>
  )
}

function SectionList() {
  const b = useB()
  // Header / footer templates (Round F): the big button changes that part's design instead of adding
  // page sections, which do not belong in a header.
  const tplType = hostTemplate()?.type
  const partKind: SectionKind | null = tplType === 'header' ? 'nav' : tplType === 'footer' ? 'footer' : null
  const part = partKind ? b.doc.sections.find((x) => x.kind === partKind) : undefined
  const all = b.doc.sections
  const head = all.filter((s) => s.kind === 'nav' && isPinned(s.kind))
  const tail = all.filter((s) => s.kind === 'footer' && isPinned(s.kind))
  const middle = all.filter((s) => !head.includes(s) && !tail.includes(s))
  return (
    <div className="px-3 pb-6">
      {!hostTemplate() && <BasicTour />}
      {!b.milestones.dismissed && !hostTemplate() && <Checklist />}
      <div className="space-y-0.5">
        {head.map((s) => (
          <Row key={s.id} s={s} />
        ))}
        <Reorder.Group axis="y" values={middle.map((s) => s.id)} onReorder={(ids) => b.dispatch({ type: 'reorder', ids })} className="space-y-0.5">
          {middle.map((s) => (
            <DraggableRow key={s.id} s={s} />
          ))}
        </Reorder.Group>
        {tail.map((s) => (
          <Row key={s.id} s={s} />
        ))}
      </div>
      {partKind ? (
        <button
          type="button"
          onClick={() => (part ? openLibrary({ mode: 'change', sectionId: part.id, kind: part.kind }) : openLibrary({ mode: 'add', kind: partKind }))}
          data-wb-part-design=""
          className="mx-2 mt-3 flex w-[calc(100%-1rem)] items-center gap-3 rounded-xl bg-accent px-4 py-3.5 text-left text-white shadow-lg shadow-accent/20 transition hover:brightness-110"
        >
          <span className="grid size-9 shrink-0 place-items-center rounded-lg bg-white/20">
            <LayoutTemplate size={19} />
          </span>
          <span className="min-w-0">
            <span className="block text-[15px] font-semibold">{partKind === 'nav' ? t('Change the header design') : t('Change the footer design')}</span>
            <span className="block text-[12px] text-white/80">{partKind === 'nav' ? t('Logo, menu and button: pick a look with a preview') : t('Links, contact and copyright: pick a look with a preview')}</span>
          </span>
        </button>
      ) : (
        <button
          type="button"
          onClick={() => {
            b.setInsertAt(null)
            b.setBasicView('add')
          }}
          data-wb-add-ready=""
          className="mx-2 mt-3 flex w-[calc(100%-1rem)] items-center gap-3 rounded-xl bg-accent px-4 py-3.5 text-left text-white shadow-lg shadow-accent/20 transition hover:brightness-110"
        >
          <span className="grid size-9 shrink-0 place-items-center rounded-lg bg-white/20">
            <Plus size={19} />
          </span>
          <span className="min-w-0">
            <span className="block text-[15px] font-semibold">{t('Add a ready section')}</span>
            <span className="block text-[12px] text-white/80">{t('Welcome, services, reviews, contact… with a preview')}</span>
          </span>
        </button>
      )}
      <div className="mx-2 mt-5 flex gap-3 rounded-xl bg-white/[0.03] p-3.5 ring-1 ring-white/[0.05]">
        <Lightbulb size={17} className="mt-px shrink-0 text-amber-300/90" />
        <p className="text-[12.5px] leading-relaxed text-ink-300">
          {t('Double-click any text on the page and type over it. Drag the rows to reorder them.')}
        </p>
      </div>
    </div>
  )
}

/* ---------- Editor ---------- */
function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="border-t border-white/[0.06] px-5 py-5">
      <h3 className="mb-3.5 text-[11px] font-semibold uppercase tracking-[.1em] text-ink-500">{title}</h3>
      <div className="space-y-4">{children}</div>
    </section>
  )
}

function TextField({ s, el, label, multiline, compact, mono }: { s: Section; el: string; label?: string; multiline?: boolean; compact?: boolean; mono?: boolean }) {
  const b = useB()
  const value = getValue(s, el)
  const ref = useRef<HTMLTextAreaElement>(null)
  useLayoutEffect(() => {
    const t = ref.current
    if (!t) return
    t.style.height = 'auto'
    t.style.height = `${t.scrollHeight}px`
  }, [value])
  const kind = fieldKind(s, el)
  if (!mono && richKind(kind) && (multiline || isRich(value)))
    return (
      <div className="block">
        {label && <span className="mb-1.5 block text-[12.5px] font-medium text-ink-300">{label}</span>}
        <RichField
          value={value}
          variant="basic"
          dataField={el}
          rows={compact ? 1 : 2}
          multiline={!!multiline}
          lists={!!multiline && kind === 'text'}
          placeholder={t('Type here…')}
          onChange={(v) => b.dispatch({ type: 'field', id: s.id, el, value: v })}
          onFocus={() => b.setActiveField({ sectionId: s.id, el })}
          onBlur={() => b.setActiveField(null)}
        />
      </div>
    )
  return (
    <label className="block">
      {label && <span className="mb-1.5 block text-[12.5px] font-medium text-ink-300">{label}</span>}
      <textarea
        ref={ref}
        data-field={el}
        rows={1}
        value={value}
        placeholder={t('Type here…')}
        onChange={(e) => b.dispatch({ type: 'field', id: s.id, el, value: multiline ? e.target.value : e.target.value.replace(/\n/g, ' ') })}
        onFocus={() => b.setActiveField({ sectionId: s.id, el })}
        onBlur={() => b.setActiveField(null)}
        onKeyDown={(e) => !multiline && e.key === 'Enter' && e.preventDefault()}
        className={cn(
          'block w-full resize-none overflow-hidden rounded-[10px] border border-white/[0.08] bg-ink-800 px-3 text-ink-100 outline-none transition placeholder:text-ink-500 hover:border-white/15 focus:border-accent focus:ring-4 focus:ring-accent/20',
          compact ? 'py-2 text-[13.5px]' : 'py-2.5 text-[14px] leading-snug',
          mono && 'whitespace-pre bg-[#111214] font-mono !text-[12px] !leading-[1.7] overflow-x-auto',
        )}
        spellCheck={!mono}
        wrap={mono ? 'off' : undefined}
      />
    </label>
  )
}

function ImageField({ s, el, label, fallback }: { s: Section; el: string; label: string; fallback?: string }) {
  const b = useB()
  const [open, setOpen] = useState(false)
  const url = getValue(s, el) || fallback || ''
  const set = (v: string) => b.dispatch({ type: 'field', id: s.id, el, value: v })
  const media = getHost().media
  const [busy, setBusy] = useState(false)
  const takeAsset = (task: Promise<MediaAsset | null>) => {
    setBusy(true)
    task
      .then((a) => a?.url && set(a.url))
      .catch((e: unknown) => b.notify(e instanceof Error && e.message ? e.message : t('The photo could not be uploaded')))
      .finally(() => setBusy(false))
  }
  return (
    <div>
      <span className="mb-1.5 block text-[12.5px] font-medium text-ink-300">{label}</span>
      <button
        type="button"
        data-field={el}
        onClick={() => setOpen((o) => !o)}
        onFocus={() => b.setActiveField({ sectionId: s.id, el })}
        onBlur={() => b.setActiveField(null)}
        className="group relative block aspect-[16/10] w-full overflow-hidden rounded-xl ring-1 ring-white/10 outline-none focus-visible:ring-2 focus-visible:ring-accent"
      >
        <img src={sized(url, 600)} alt="" className="size-full object-cover transition-transform duration-500 group-hover:scale-[1.03]" />
        <span className="absolute inset-x-0 bottom-0 flex items-center justify-center bg-gradient-to-t from-black/70 to-transparent pb-3 pt-8 text-[13px] font-semibold text-white">
          {open ? t('Close') : t('Change photo')}
        </span>
      </button>
      <AnimatePresence initial={false}>
        {open && (
          <motion.div initial={{ height: 0, opacity: 0 }} animate={{ height: 'auto', opacity: 1 }} exit={{ height: 0, opacity: 0 }} transition={{ duration: 0.3, ease }} className="overflow-hidden">
            <div className="grid grid-cols-4 gap-1.5 pt-2.5">
              {IMAGES.map((img) => (
                <button
                  key={img.url}
                  type="button"
                  title={img.alt}
                  onClick={() => set(img.url)}
                  className={cn('relative aspect-square overflow-hidden rounded-lg ring-2 transition', url === img.url ? 'ring-accent' : 'ring-transparent hover:ring-white/30')}
                >
                  <img src={sized(img.url, 200)} alt={img.alt} className="size-full object-cover" />
                  {url === img.url && (
                    <span className="absolute right-1 top-1 grid size-4 place-items-center rounded-full bg-accent text-white">
                      <Check size={10} strokeWidth={3} />
                    </span>
                  )}
                </button>
              ))}
            </div>
            {media.pick && (
              <button
                type="button"
                disabled={busy}
                onClick={() => takeAsset(media.pick!('image'))}
                className="mt-2 flex h-10 w-full items-center justify-center gap-2 rounded-[10px] border border-white/15 text-[13px] font-medium text-ink-200 transition hover:border-accent/60 hover:text-white disabled:opacity-60"
              >
                <Images size={15} /> {t('Choose from the Media Library')}
              </button>
            )}
            <label className={cn('mt-2 flex h-10 cursor-pointer items-center justify-center gap-2 rounded-[10px] border border-dashed border-white/15 text-[13px] font-medium text-ink-200 transition hover:border-accent/60 hover:text-white', busy && 'pointer-events-none opacity-60')}>
              {busy ? <LoaderCircle size={15} className="animate-spin" /> : <Upload size={15} />} {t('Upload from computer')}
              <input
                type="file"
                accept="image/*"
                className="sr-only"
                disabled={busy}
                onChange={(e) => {
                  const f = e.target.files?.[0]
                  e.target.value = ''
                  if (f) takeAsset(media.upload(f, 'image'))
                }}
              />
            </label>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}

function Choice({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <span className="mb-2 block text-[12.5px] font-medium text-ink-300">{label}</span>
      {children}
    </div>
  )
}

const SPACING = [
  { value: '64', label: t('Small') },
  { value: '112', label: 'Normal' },
  { value: '160', label: t('Large') },
] as const

function SectionEditor({ s }: { s: Section }) {
  return isSlot(s.kind) ? <SlotNote s={s} /> : <SectionFields s={s} />
}

/**
 * The slot of a site layout: what it is for, and the regions' settings (content keys the server
 * reads from the published doc, contract §11.13): sticky / overlay header, footer at the bottom.
 */
export function SlotNote({ s }: { s: Section }) {
  const b = useB()
  const set = (key: string, on: boolean) => b.dispatch({ type: 'content', id: s.id, key, value: on ? '1' : '', label: t('Layout settings changed') })
  return (
    <div className="space-y-4 p-4 text-[13px] leading-relaxed text-ink-300" data-wb-slot-note="">
      <div>
        <b className="mb-1 block text-[14px] font-semibold text-ink-100">{t('Page content')}</b>
        {t('Each page shows its own content here. Put the header above this box and the footer below it; they show on every page this layout covers.')}
      </div>
      <div className="space-y-3" data-wb-slot-settings="">
        <Toggle label={t('Header stays on top while scrolling')} on={s.content.sticky === '1'} onChange={(v) => set('sticky', v)} />
        <Toggle label={t('Header over the first section (transparent)')} on={s.content.overlay === '1'} onChange={(v) => set('overlay', v)} />
        <Toggle label={t('Footer at the bottom of short pages')} on={s.content.stretch === '1'} onChange={(v) => set('stretch', v)} />
      </div>
    </div>
  )
}

function SectionFields({ s }: { s: Section }) {
  const b = useB()
  const itemImages = !!currentVariant(s)?.itemImages
  const def = KINDS[s.kind]
  const root = useRef<HTMLDivElement>(null)
  const idx = b.doc.sections.findIndex((x) => x.id === s.id)
  // A code section of a page the host's element editor draws: its blocks, not the code fields.
  const seam = elementsSeam()
  const HostBasic = s.kind === 'code' && seam?.Basic && seam.handles(b.doc) ? seam.Basic : null
  // A code section is published as its own markup: its background, decoration and motion settings are not printed, so Simple mode does not offer them.
  const codeSec = s.kind === 'code'
  const sum = hostSummary(b.doc, s)

  useEffect(() => {
    const req = b.focusReq
    if (!req || req.sectionId !== s.id || !req.el) return
    const t = window.setTimeout(() => {
      // Don't steal focus from inline (double-click) editing on the canvas.
      if ((document.activeElement as HTMLElement | null)?.isContentEditable) return
      const node = root.current?.querySelector<HTMLElement>(`[data-field="${req.el}"]`)
      if (!node) return
      node.scrollIntoView({ block: 'center', behavior: 'smooth' })
      node.focus({ preventScroll: true })
      node.classList.remove('flash')
      void node.offsetWidth
      node.classList.add('flash')
    }, 180)
    return () => window.clearTimeout(t)
  }, [b.focusReq, s.id])

  const padT = getBox(s).padding.t
  const nearest = SPACING.reduce((a, c) => (Math.abs(Number(c.value) - padT) < Math.abs(Number(a.value) - padT) ? c : a)).value

  return (
    <div ref={root} className="pb-8">
      <div className="flex items-center gap-3 px-4 pb-4">
        <button
          type="button"
          aria-label={t('Back to sections')}
          onClick={() => {
            b.select(null)
            b.setBasicView('list')
          }}
          className="grid size-9 place-items-center rounded-lg text-ink-300 transition hover:bg-white/[0.07] hover:text-white"
        >
          <ArrowLeft size={18} />
        </button>
        <Thumb s={s} size={34} />
        <div className="min-w-0">
          <div className="truncate text-[15px] font-semibold text-ink-100">{sum ? sum.title : s.name}</div>
          <div className="text-[12px] text-ink-500">
            {idx >= 0 ? t('Section {v} / {count}', { v: idx + 1, count: b.doc.sections.length }) : t('Inner container')}
          </div>
        </div>
      </div>

      <DesignPicker s={s} />

      {HostBasic && <HostBasic s={s} />}

      {codeSec && !HostBasic && (
        <Group title={t('Code section')}>
          <p className="text-[12.5px] leading-relaxed text-ink-400">{t('This part of the design is its own code, which Simple mode does not show. To change it, switch to Studio.')}</p>
          <button type="button" onClick={() => b.setMode('studio')} className="h-9 rounded-lg bg-white/[0.07] px-3 text-[12.5px] text-ink-100 transition hover:bg-white/[0.12]">
            {t('Switch to Studio')}
          </button>
        </Group>
      )}

      {!codeSec && (() => {
        const visible = def.fields.filter((f) => f.el !== 'image' && (!f.showIf || f.showIf(s)))
        const groups = [...new Set(visible.map((f) => f.group ?? t('Texts')))]
        return groups.map((g) => (
          <Group key={g} title={g}>
            {visible
              .filter((f) => (f.group ?? t('Texts')) === g)
              .map((f) => (
                <div key={f.key}>
                  <TextField s={s} el={f.key} label={f.label} multiline={f.multiline} mono={f.el === 'code'} />
                  {(f.el === 'button' || f.el === 'link') && <LinkField s={s} el={f.key} />}
                  {f.hint && <p className="mt-1.5 text-[11.5px] leading-relaxed text-ink-500">{f.hint}</p>}
                </div>
              ))}
          </Group>
        ))
      })()}

      <FormPanels s={s} />

      {def.items && (
        <Group title={def.items.label}>
          <div className="space-y-2">
            <AnimatePresence initial={false}>
              {s.items.map((it, n) => (
                <motion.div
                  key={it.id}
                  layout
                  initial={{ opacity: 0, height: 0 }}
                  animate={{ opacity: 1, height: 'auto' }}
                  exit={{ opacity: 0, height: 0 }}
                  transition={{ duration: 0.25, ease }}
                  className="overflow-hidden"
                >
                  <div className="flex gap-2 rounded-xl bg-white/[0.025] p-2 ring-1 ring-white/[0.05]">
                    <span className="mt-2.5 w-5 shrink-0 text-center text-[11px] font-semibold text-ink-500">{n + 1}</span>
                    <div className="min-w-0 flex-1 space-y-1.5">
                      {itemImages && <ImageField s={s} el={`items.${it.id}.image`} label={t('Photo {v}', { v: n + 1 })} fallback={IMAGES[n % IMAGES.length].url} />}
                      {s.kind === 'features' && !itemImages && (
                        <div className="flex flex-wrap gap-1">
                          {Object.entries(FEATURE_ICONS).map(([k, I]) => (
                            <button
                              key={k}
                              type="button"
                              aria-label={k}
                              onClick={() => b.dispatch({ type: 'itemPatch', id: s.id, itemId: it.id, patch: { icon: k } })}
                              className={cn('grid size-7 place-items-center rounded-md transition', (it.icon ?? '') === k ? 'bg-accent text-white' : 'text-ink-400 hover:bg-white/[0.07] hover:text-white')}
                            >
                              <I size={14} />
                            </button>
                          ))}
                        </div>
                      )}
                      <TextField s={s} el={`items.${it.id}.title`} compact />
                      {def.items?.titleEl === 'link' && <LinkField s={s} el={`items.${it.id}.title`} />}
                      {def.items?.textLabel && !itemImages && <TextField s={s} el={`items.${it.id}.text`} multiline compact />}
                    </div>
                    <button
                      type="button"
                      aria-label={t('Remove')}
                      onClick={() => b.dispatch({ type: 'removeItem', id: s.id, itemId: it.id })}
                      className="mt-1 grid size-8 shrink-0 place-items-center rounded-lg text-ink-500 transition hover:bg-red-500/15 hover:text-red-300"
                    >
                      <X size={15} />
                    </button>
                  </div>
                </motion.div>
              ))}
            </AnimatePresence>
          </div>
          {s.items.length < def.items.max && (
            <button
              type="button"
              onClick={() => b.dispatch({ type: 'addItem', id: s.id })}
              className="flex h-10 w-full items-center justify-center gap-2 rounded-[10px] border border-dashed border-white/15 text-[13px] font-medium text-ink-200 transition hover:border-accent/60 hover:text-white"
            >
              <Plus size={15} /> {def.items.add}
            </button>
          )}
        </Group>
      )}

      {(def.fields.some((f) => f.el === 'image' && (!f.showIf || f.showIf(s))) || def.options) && (
        <Group title={t('Image')}>
          {def.options?.map((o) => (
            <Choice key={o.key} label={o.label}>
              <Segmented
                id={`opt-${o.key}`}
                value={s.content[o.key] ?? o.choices[0].value}
                onChange={(v) => b.dispatch({ type: 'content', id: s.id, key: o.key, value: v, label: t('{label} changed', { label: o.label }) })}
                options={o.choices.map((c) => ({ value: c.value, label: c.label }))}
              />
            </Choice>
          ))}
          {def.fields
            .filter((f) => f.el === 'image' && (!f.showIf || f.showIf(s)))
            .map((f) => (
              <ImageField key={f.key} s={s} el={f.key} label={f.label} />
            ))}
        </Group>
      )}

      {s.kind === 'layout' && <LayoutGroups s={s} />}

      {!codeSec && (
      <Group title={t('Appearance')}>
        <Choice label={t('Background color')}>
          <div className="flex justify-between">
            {PALETTES.map((p) => {
              const v = palette(p.id, b.doc.site.brand)
              const on = s.style.palette === p.id && !s.style.bg
              return (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => b.dispatch({ type: 'style', id: s.id, patch: { palette: p.id, bg: undefined }, label: t('Background changed') })}
                  className="group flex flex-col items-center gap-1.5"
                >
                  <span
                    className={cn(
                      'relative grid size-11 place-items-center rounded-full text-[13px] font-semibold ring-1 ring-inset ring-white/15 transition-transform duration-200 group-hover:scale-105',
                      on && 'ring-2 ring-offset-[3px] ring-offset-ink-900 !ring-accent',
                    )}
                    style={{ background: v.bg, color: v.fg }}
                  >
                    Aa
                  </span>
                  <span className={cn('text-[11.5px]', on ? 'font-semibold text-ink-100' : 'text-ink-400')}>{p.name}</span>
                </button>
              )
            })}
          </div>
        </Choice>
        {def.align && (
          <Choice label={t('Alignment')}>
            <Segmented
              id={`align-${s.id}`}
              value={s.style.align}
              onChange={(v) => b.dispatch({ type: 'style', id: s.id, patch: { align: v }, label: t('Alignment changed') })}
              options={[
                { value: 'left', label: t('Left'), icon: AlignLeft },
                { value: 'center', label: t('Center'), icon: AlignCenter },
              ]}
            />
          </Choice>
        )}
        {def.spacing && (
          <Choice label={t('Top and bottom spacing')}>
            <Segmented
              id={`space-${s.id}`}
              value={nearest}
              onChange={(v) => b.dispatch({ type: 'box', id: s.id, patch: { padding: { ...getBox(s).padding, t: Number(v), b: Number(v) } } })}
              options={SPACING.map((x) => ({ value: x.value, label: x.label }))}
            />
            <p className="mt-2 text-[12px] leading-relaxed text-ink-500">{t('Tip: you can also drag the green “Top/Bottom spacing” labels on the page.')}</p>
          </Choice>
        )}
      </Group>

      )}

      {!codeSec && (
      <Group title={t('Background decoration')}>
        <DecorPicker value={getBg(s).decor} size="lg" onChange={(d) => b.dispatch({ type: 'bg', id: s.id, patch: { decor: d }, label: t('Background decoration changed') })} />
        {getBg(s).decor !== 'none' && (
          <Choice label={t('Intensity')}>
            <Segmented
              id={`dop-${s.id}`}
              value={String(getBg(s).decorOpacity <= 10 ? 8 : getBg(s).decorOpacity >= 26 ? 34 : 16)}
              onChange={(v) => b.dispatch({ type: 'bg', id: s.id, patch: { decorOpacity: Number(v) } })}
              options={[
                { value: '8', label: t('Faint') },
                { value: '16', label: 'Normal' },
                { value: '34', label: t('Strong') },
              ]}
            />
            {POSITIONED_DECOR.includes(getBg(s).decor) && <p className="mt-2 text-[12px] leading-relaxed text-ink-500">{t('Drag the blue “Decor” label on the page to move it.')}</p>}
          </Choice>
        )}
        <Choice label={t('Bottom edge shape')}>
          <ShapePicker value={getBg(s).shapeBottom ?? 'none'} size="lg" flip={getBg(s).shapeFlip} onChange={(v) => b.dispatch({ type: 'bg', id: s.id, patch: { shapeBottom: v === 'none' ? undefined : v } })} />
          {getBg(s).shapeBottom && getBg(s).shapeBottom !== 'none' && <p className="mt-2 text-[12px] leading-relaxed text-ink-500">{t('The shape is white; pick another color in Studio mode.')}</p>}
        </Choice>
        <Choice label={t('Background photo')}>
          <Segmented
            id={`bgt-${s.id}`}
            value={getBg(s).type === 'image' ? 'image' : 'none'}
            onChange={(v) => b.dispatch({ type: 'bg', id: s.id, patch: v === 'image' ? { type: 'image', image: getBg(s).image ?? IMAGES[6].url } : { type: 'color' } })}
            options={[
              { value: 'none', label: t('None') },
              { value: 'image', label: t('Use a photo') },
            ]}
          />
          {getBg(s).type === 'image' && (
            <div className="mt-2.5 grid grid-cols-4 gap-1.5">
              {IMAGES.map((img) => (
                <button
                  key={img.url}
                  type="button"
                  title={img.alt}
                  onClick={() => b.dispatch({ type: 'bg', id: s.id, patch: { image: img.url } })}
                  className={cn('aspect-square overflow-hidden rounded-lg ring-2 transition', getBg(s).image === img.url ? 'ring-accent' : 'ring-transparent hover:ring-white/30')}
                >
                  <img src={sized(img.url, 200)} alt={img.alt} className="size-full object-cover" />
                </button>
              ))}
            </div>
          )}
        </Choice>
      </Group>
      )}

      {GRID_CAPS[s.kind]?.cols && (
        <Group title={t('Card layout')}>
          <Choice label={t('Cards per row')}>
            <Segmented
              id={`cols-${s.id}`}
              value={String(Math.min(4, Math.max(1, getGrid(s).cols)))}
              onChange={(v) => b.dispatch({ type: 'grid', id: s.id, patch: { cols: Number(v), colsT: Math.min(Number(v), 2) } })}
              options={['1', '2', '3', '4'].map((v) => ({ value: v, label: v }))}
            />
          </Choice>
          <Choice label={t('Space between cards')}>
            <Segmented
              id={`cgap-${s.id}`}
              value={String(getGrid(s).gapX <= 4 ? 1 : getGrid(s).gapX >= 28 ? 32 : 16)}
              onChange={(v) => b.dispatch({ type: 'grid', id: s.id, patch: { gapX: Number(v), gapY: Number(v) } })}
              options={[
                { value: '1', label: t('Tight') },
                { value: '16', label: 'Normal' },
                { value: '32', label: t('Wide') },
              ]}
            />
          </Choice>
          <p className="text-[12px] leading-relaxed text-ink-500">{t('On phones the cards stack automatically. Detailed grid settings are in Studio.')}</p>
        </Group>
      )}

      {!codeSec && (
      <Group title={t('Motion')}>
        <Choice label={t('Fade in on scroll')}>
          <Segmented
            id={`anim-${s.id}`}
            value={getMotion(s).entrance}
            onChange={(v) => {
              b.dispatch({ type: 'style', id: s.id, patch: motionPatch(s, { entrance: v }), label: t('Motion changed') })
              if (v !== 'none') window.setTimeout(() => replayMotion(s.id), 60)
            }}
            options={[
              { value: 'none', label: t('None') },
              { value: 'fade', label: t('Fade') },
              { value: 'fade-up', label: t('Slide') },
              { value: 'zoom-in', label: t('Grow') },
            ]}
          />
          {!['none', 'fade', 'fade-up', 'zoom-in'].includes(getMotion(s).entrance) && <p className="mt-2 text-[12px] text-ink-400">{t('Selected in Studio:')} {entranceLabel(getMotion(s).entrance)}</p>}
        </Choice>
        {getMotion(s).entrance !== 'none' && (
          <>
            {!!GRID_CAPS[s.kind]?.cols && (
              <label className="flex items-center justify-between gap-3 text-[12.5px] font-medium text-ink-300">
                {t('Reveal cards one by one')}
                <Toggle label={t('Reveal cards one by one')} on={getMotion(s).stagger} onChange={(v) => b.dispatch({ type: 'style', id: s.id, patch: motionPatch(s, { stagger: v }), label: t('Motion changed') })} />
              </label>
            )}
            <button type="button" onClick={() => replayMotion(s.id)} className="flex h-9 w-full items-center justify-center gap-2 rounded-xl bg-white/[0.05] text-[12.5px] font-medium text-ink-200 ring-1 ring-white/[0.06] transition hover:bg-white/[0.08] hover:text-white">
              <Play size={12} className="fill-current" /> {t('Preview')}
            </button>
          </>
        )}
        <p className="text-[12px] text-ink-500">{t('Content is not hidden while you edit; the effect plays in preview (P) and on the live site.')}</p>
      </Group>
      )}

      <Group title={t('Section')}>
        <div className="grid grid-cols-5 gap-1.5">
          {[
            { i: ArrowUp, l: t('Up'), f: () => b.dispatch({ type: 'move', id: s.id, dir: -1 }), off: isPinned(s.kind) },
            { i: ArrowDown, l: t('Down'), f: () => b.dispatch({ type: 'move', id: s.id, dir: 1 }), off: isPinned(s.kind) },
            { i: Copy, l: t('Duplicate'), f: () => b.dispatch({ type: 'duplicate', id: s.id }), off: isPinned(s.kind) },
            { i: s.hidden ? Eye : EyeOff, l: s.hidden ? t('Show') : t('Hide'), f: () => b.dispatch({ type: 'toggleHidden', id: s.id }) },
            { i: Trash2, l: t('Delete'), f: () => b.remove(s.id), off: isPinned(s.kind), danger: true },
          ].map(({ i: I, l, f, off, danger }) => (
            <button
              key={l}
              type="button"
              disabled={off}
              onClick={f}
              className={cn(
                'flex h-[58px] flex-col items-center justify-center gap-1.5 rounded-xl bg-white/[0.035] text-[11.5px] font-medium text-ink-300 ring-1 ring-white/[0.05] transition disabled:opacity-30',
                danger ? 'hover:bg-red-500/15 hover:text-red-300' : 'hover:bg-white/[0.07] hover:text-white',
              )}
            >
              <I size={16} strokeWidth={1.8} />
              {l}
            </button>
          ))}
        </div>
        {isPinned(s.kind) && <p className="text-[12px] text-ink-500">{t('This section is fixed on the page; it cannot be moved or deleted.')}</p>}
      </Group>
    </div>
  )
}

/* ---------- Add section ---------- */
function Bar({ w, c, h = 3 }: { w: string; c: string; h?: number }) {
  return <span className="block rounded-full" style={{ width: w, height: h, background: c }} />
}

function TemplateThumb({ kind }: { kind: SectionKind }) {
  const { doc } = useB()
  const brand = doc.site.brand
  const light = { bg: '#f4f5f7', fg: '#1b1d22', mute: '#c9ccd3' }
  const box = 'flex size-full flex-col justify-center gap-1.5 p-3'
  switch (kind) {
    case 'hero':
    case 'cta':
      return (
        <div className={cn(box, kind === 'cta' && 'items-center')} style={{ background: brand }}>
          <Bar w="62%" h={6} c="#fff" />
          <Bar w="44%" h={6} c="rgba(255,255,255,.75)" />
          <span className="mt-1 flex gap-1">
            <span className="h-2.5 w-7 rounded-sm bg-white" />
            <span className="h-2.5 w-7 rounded-sm ring-1 ring-white/80" />
          </span>
        </div>
      )
    case 'features':
      return (
        <div className={box} style={{ background: light.bg }}>
          <Bar w="50%" h={5} c={light.fg} />
          <span className="mt-1 grid grid-cols-3 gap-1">
            {[0, 1, 2].map((i) => (
              <span key={i} className="flex h-8 flex-col gap-1 rounded-sm bg-white p-1">
                <span className="size-1.5 rounded-sm" style={{ background: brand }} />
                <Bar w="80%" c={light.mute} h={2} />
              </span>
            ))}
          </span>
        </div>
      )
    case 'media':
      return (
        <div className="flex size-full items-center gap-2 p-3" style={{ background: light.bg }}>
          <img src={sized(IMAGES[0].url, 160)} alt="" className="h-full w-1/2 rounded-sm object-cover" />
          <span className="flex flex-1 flex-col gap-1.5">
            <Bar w="90%" h={4} c={light.fg} />
            <Bar w="70%" c={light.mute} />
            <Bar w="40%" c={brand} />
          </span>
        </div>
      )
    case 'steps':
      return (
        <div className={box} style={{ background: '#16171a' }}>
          <Bar w="44%" h={5} c="#f2f3f5" />
          <span className="mt-1 grid grid-cols-3 gap-1.5">
            {['01', '02', '03'].map((n) => (
              <span key={n} className="flex flex-col gap-1">
                <span className="font-serif text-[11px] leading-none" style={{ color: '#9db0ff' }}>
                  {n}
                </span>
                <Bar w="85%" c="rgba(255,255,255,.25)" h={2} />
              </span>
            ))}
          </span>
        </div>
      )
    case 'quote':
      return (
        <div className={cn(box, 'items-center')} style={{ background: '#f3ece1' }}>
          <span className="font-serif text-[20px] leading-none" style={{ color: brand }}>
            “
          </span>
          <Bar w="80%" h={4} c="#2a2219" />
          <Bar w="60%" h={4} c="#2a2219" />
          <span className="mt-0.5 size-3 rounded-full bg-[#2a2219]" />
        </div>
      )
    case 'faq':
      return (
        <div className={box} style={{ background: '#fff' }}>
          {[0, 1, 2].map((i) => (
            <span key={i} className="flex items-center justify-between border-b border-[#e6e7ea] pb-1">
              <Bar w="60%" h={3} c={light.fg} />
              <span className="size-1.5 rounded-full" style={{ background: brand }} />
            </span>
          ))}
        </div>
      )
    case 'banner':
      return (
        <div className="flex size-full flex-col justify-center p-3" style={{ background: '#fff' }}>
          <span className="flex h-4 items-center justify-center gap-1 rounded-sm" style={{ background: light.bg }}>
            <Bar w="40%" c={light.mute} h={2} />
            <Bar w="20%" c={brand} h={2} />
          </span>
        </div>
      )
    case 'form':
      return (
        <div className="grid size-full grid-cols-2 gap-2 p-3" style={{ background: light.bg }}>
          <span className="flex flex-col justify-center gap-1.5">
            <Bar w="80%" h={5} c={light.fg} />
            <Bar w="60%" c={light.mute} />
          </span>
          <span className="flex flex-col justify-center gap-1">
            <span className="h-2.5 rounded-sm bg-white" />
            <span className="h-2.5 rounded-sm bg-white" />
            <span className="h-2.5 w-1/2 rounded-sm" style={{ background: brand }} />
          </span>
        </div>
      )
    default:
      return (
        <div className="flex size-full flex-col gap-1.5 p-3" style={{ background: '#fff' }}>
          <img src={sized(IMAGES[1].url, 200)} alt="" className="h-[70%] w-full rounded-sm object-cover" />
          <Bar w="50%" c={light.mute} h={2} />
        </div>
      )
  }
}

function AddSection() {
  const b = useB()
  const sections = b.doc.sections
  const sel = sections.findIndex((s) => s.id === b.selection?.sectionId)
  const at = b.insertAt ?? (sel >= 0 ? sel + 1 : null)
  const after = at != null ? sections[at - 1] : null
  const add = (p: Payload) => b.add(p, at ?? undefined)
  return (
    <div className="pb-8">
      <div className="flex items-center gap-3 px-4 pb-1">
        <button
          type="button"
          aria-label={t('Back')}
          onClick={() => b.setBasicView(b.selection ? 'editor' : 'list')}
          className="grid size-9 place-items-center rounded-lg text-ink-300 transition hover:bg-white/[0.07] hover:text-white"
        >
          <ArrowLeft size={18} />
        </button>
        <div>
          <div className="text-[15px] font-semibold text-ink-100">{t('Add a new section')}</div>
          <div className="text-[12px] text-ink-500">{t('Click one you like or drag it onto the page.')}</div>
        </div>
      </div>
      {after && (
        <div className="mx-5 mt-3 flex items-center gap-2 rounded-lg bg-accent/10 px-3 py-2 text-[12.5px] text-accent-soft">
          <ArrowDown size={14} /> <span className="truncate"><b className="font-semibold">{after.name}</b> {t('section — the new one goes below it')}</span>
        </div>
      )}
      <div className="mx-5 mt-4">
        <LibraryButton index={at ?? undefined} />
      </div>
      {b.saved.length > 0 && (
        <>
          <div className="px-5 pt-6 text-[11px] font-semibold uppercase tracking-[.1em] text-ink-500">{t('Saved by you')}</div>
          <div className="space-y-1 px-4 pt-2">
            {b.saved.map((c) => (
              <div key={c.id} className="group flex items-center gap-3 rounded-xl px-2 py-2 transition hover:bg-white/[0.04]">
                <button type="button" onClick={() => add({ kind: c.section.kind, label: c.name, section: c.section })} className="flex min-w-0 flex-1 items-center gap-3 text-left">
                  <span className="grid size-9 shrink-0 place-items-center rounded-[10px] bg-accent/15 text-accent-soft">
                    <Bookmark size={15} />
                  </span>
                  <span className="min-w-0">
                    <span className="block truncate text-[13.5px] font-medium text-ink-100">{c.name}</span>
                    <span className="block text-[11.5px] text-ink-500">{KINDS[c.section.kind].name}</span>
                  </span>
                </button>
                <button type="button" aria-label={t('Remove')} onClick={() => b.removeSaved(c.id)} className="grid size-7 place-items-center rounded-lg text-ink-500 opacity-0 transition hover:bg-red-500/15 hover:text-red-300 group-hover:opacity-100">
                  <X size={13} />
                </button>
              </div>
            ))}
          </div>
        </>
      )}
      <div className="px-5 pt-6 text-[11px] font-semibold uppercase tracking-[.1em] text-ink-500">{t('Pick a ready-made section')}</div>
      <div className="grid grid-cols-2 gap-3 px-5 pt-3">
        {TEMPLATES.map((t, i) => (
          <motion.button
            key={t.kind}
            type="button"
            draggable
            onDragStartCapture={(e: React.DragEvent) => {
              e.dataTransfer.setData('text/plain', t.label)
              e.dataTransfer.effectAllowed = 'copy'
              b.setDragging(t)
            }}
            onDragEndCapture={() => {
              b.setDragging(null)
              b.setDrop(null)
            }}
            initial={{ opacity: 0, y: 10 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ delay: 0.03 * i, duration: 0.3, ease }}
            whileHover={{ y: -2 }}
            whileTap={{ scale: 0.97 }}
            onClick={() => add(t)}
            className="group text-left"
          >
            <span className="block aspect-[16/10] overflow-hidden rounded-xl ring-1 ring-white/10 transition group-hover:ring-2 group-hover:ring-accent">
              <TemplateThumb kind={t.kind} />
            </span>
            <span className="mt-2 block text-[13px] font-medium text-ink-100">{t.label}</span>
            <span className="block text-[11.5px] leading-snug text-ink-500">{KINDS[t.kind].blurb}</span>
          </motion.button>
        ))}
      </div>
      <div className="px-4 pt-5">
        <button
          type="button"
          onClick={() => add({ kind: 'layout', label: t('Flexbox container'), section: createLayout('flex', FLEX_STRUCTURES[0].id) })}
          className="flex w-full items-center gap-3 rounded-xl px-3 py-3 text-left border border-dashed border-white/15 transition hover:border-accent hover:bg-white/[0.04]"
        >
          <span className="grid size-9 shrink-0 place-items-center rounded-[10px] bg-white/[0.06] text-ink-300">
            <SquareDashed size={16} />
          </span>
          <span className="min-w-0">
            <span className="block text-[13.5px] font-medium text-ink-100">{t('Empty boxes (design it yourself)')}</span>
            <span className="block text-[11.5px] text-ink-500">{t('Boxes side by side that you fill with text, pictures and buttons.')}</span>
          </span>
        </button>
      </div>
    </div>
  )
}

/* ---------- Design ---------- */
function DesignTab() {
  const b = useB()
  const site = b.doc.site
  return (
    <div className="pb-8">
      <Group title={t('Brand color')}>
        <p className="-mt-1 text-[12.5px] leading-snug text-ink-400">{t('Buttons, highlights and brand-colored sections use this color.')}</p>
        <div className="grid grid-cols-6 gap-2">
          {BRANDS.map((c) => {
            const on = site.brand === c.value
            return (
              <button key={c.value} type="button" onClick={() => b.dispatch({ type: 'site', patch: { brand: c.value } })} className="group flex flex-col items-center gap-1.5">
                <span
                  className={cn('grid size-9 place-items-center rounded-full text-white ring-1 ring-inset ring-white/15 transition-transform group-hover:scale-110', on && 'ring-2 ring-offset-[3px] ring-offset-ink-900 !ring-accent')}
                  style={{ background: c.value }}
                >
                  {on && (
                    <motion.span initial={{ scale: 0 }} animate={{ scale: 1 }} transition={spring}>
                      <Check size={15} strokeWidth={3} />
                    </motion.span>
                  )}
                </span>
                <span className={cn('text-[11px]', on ? 'text-ink-100' : 'text-ink-500')}>{c.name}</span>
              </button>
            )
          })}
        </div>
      </Group>
      <Group title={t('Text style')}>
        <p className="-mt-1 text-[12.5px] leading-snug text-ink-400">{t('Heading and body fonts change together. To pick each font separately, go to Studio › Globals › Typography.')}</p>
        <FontPresetGrid large />
      </Group>
      <Group title={t('Corners')}>
        <div className="grid grid-cols-3 gap-2">
          {(Object.keys(CORNERS) as CornerId[]).map((k) => {
            const c = CORNERS[k]
            const on = site.corners === k
            return (
              <button
                key={k}
                type="button"
                onClick={() => b.dispatch({ type: 'site', patch: { corners: k } })}
                className={cn('flex h-[76px] flex-col items-center justify-center gap-2.5 rounded-xl ring-1 transition', on ? 'bg-accent/12 ring-2 ring-accent' : 'bg-white/[0.03] ring-white/[0.07] hover:bg-white/[0.06]')}
              >
                <span className="h-5 w-12 bg-accent transition-[border-radius]" style={{ borderRadius: Math.min(c.btn, 10) }} />
                <span className={cn('text-[12px]', on ? 'font-semibold text-ink-100' : 'text-ink-400')}>{c.name}</span>
              </button>
            )
          })}
        </div>
      </Group>
      <p className="px-5 text-[12px] leading-relaxed text-ink-500">{t('These settings apply to the whole page at once. If you don\'t like the result, use undo in the top bar.')}</p>
    </div>
  )
}

/* ---------- Layout (Flexbox / Grid) ---------- */
const CELL_OPTS: { t: CellType; label: string; icon: typeof Heading }[] = [
  { t: '', label: t('Empty'), icon: SquareDashed },
  { t: 'heading', label: t('Heading'), icon: Heading },
  { t: 'text', label: t('Text'), icon: Pilcrow },
  { t: 'button', label: t('Button'), icon: RectangleHorizontal },
  { t: 'image', label: t('Image'), icon: ImageIcon },
]

function LayoutGroups({ s }: { s: Section }) {
  const b = useB()
  return (
    <>
      <Group title={t('Structure')}>
        <StructureChooser s={s} />
      </Group>
      <Group title={t('Size and spacing')}>
        <Choice label={t('Width')}>
          <Segmented
            id={`cw-${s.id}`}
            value={getBox(s).contentWidth}
            onChange={(v) => b.dispatch({ type: 'box', id: s.id, patch: v === 'full' ? { contentWidth: v, width: 100, widthUnit: '%' } : { contentWidth: v, width: 1160, widthUnit: 'px' } })}
            options={[
              { value: 'boxed', label: t('Boxed in the center') },
              { value: 'full', label: t('Full width') },
            ]}
          />
        </Choice>
        <Choice label={t('Space between cells')}>
          <Segmented
            id={`gap-${s.id}`}
            value={String(getBox(s).gapX <= 16 ? 12 : getBox(s).gapX >= 48 ? 56 : 32)}
            onChange={(v) => b.dispatch({ type: 'box', id: s.id, patch: { gapX: Number(v), gapY: Number(v) } })}
            options={[
              { value: '12', label: t('Small') },
              { value: '32', label: 'Normal' },
              { value: '56', label: t('Large') },
            ]}
          />
        </Choice>
        <Choice label={t('Top and bottom spacing')}>
          <Segmented
            id={`pad-${s.id}`}
            value={String(getBox(s).padding.t <= 48 ? 40 : getBox(s).padding.t >= 100 ? 120 : 72)}
            onChange={(v) => b.dispatch({ type: 'box', id: s.id, patch: { padding: { ...getBox(s).padding, t: Number(v), b: Number(v) } } })}
            options={[
              { value: '40', label: t('Small') },
              { value: '72', label: 'Normal' },
              { value: '120', label: t('Large') },
            ]}
          />
        </Choice>
        <p className="text-[12px] leading-relaxed text-ink-500">{t('Finer spacing settings are in Studio mode.')}</p>
      </Group>
      <Group title={t('Cells')}>
        {s.items.map((it, n) => {
          const el = `items.${it.id}.text`
          return (
            <div key={it.id} className="rounded-xl bg-white/[0.025] p-3 ring-1 ring-white/[0.05]">
              <div className="mb-2.5 text-[12.5px] font-medium text-ink-300">{t('Cell')} {n + 1}</div>
              <div className="grid grid-cols-5 gap-1">
                {CELL_OPTS.map(({ t, label, icon: I }) => (
                  <button
                    key={label}
                    type="button"
                    onClick={() => b.dispatch({ type: 'cell', id: s.id, itemId: it.id, cell: t })}
                    className={cn(
                      'flex h-12 flex-col items-center justify-center gap-1 rounded-lg text-[10.5px] font-medium transition',
                      it.title === t ? 'bg-accent/15 text-white ring-1 ring-accent' : 'text-ink-400 hover:bg-white/[0.06] hover:text-ink-100',
                    )}
                  >
                    <I size={15} strokeWidth={1.8} />
                    {label}
                  </button>
                ))}
              </div>
              {(it.title === 'heading' || it.title === 'text' || it.title === 'button') && (
                <div className="mt-2.5">
                  <TextField s={s} el={el} multiline={it.title === 'text'} compact />
                </div>
              )}
              {it.title === 'image' && (
                <div className="mt-2.5">
                  <ImageField s={s} el={el} label={t('Photo')} />
                </div>
              )}
            </div>
          )
        })}
        {s.items.length < MAX_CELLS && (
          <button
            type="button"
            data-add-cell=""
            onClick={() => b.dispatch({ type: 'appendCell', id: s.id })}
            className="flex h-10 w-full items-center justify-center gap-1.5 rounded-xl border border-dashed border-white/15 text-[13px] text-ink-300 hover:text-white"
          >
            <Plus size={14} />
            {t('Add an element to this container')}
          </button>
        )}
      </Group>
    </>
  )
}

/* ---------- First steps checklist (for beginners) ---------- */
function Checklist() {
  const b = useB()
  const m = b.milestones
  const hero = b.doc.sections.find((s) => s.kind === 'hero')
  const steps = [
    // A page without a hero (a new, empty page: patch 0026) starts by adding its first section.
    hero
      ? { done: m.title, label: t('Change the heading'), run: () => b.select({ sectionId: hero.id, el: 'title' }, { focus: true, scroll: true }) }
      : { done: b.doc.sections.length > 0, label: t('Add your first section'), run: () => b.setBasicView('add') },
    { done: m.color, label: t('Pick your site color'), run: () => b.setBasicView('design') },
    { done: m.section, label: t('Add a new section'), run: () => b.setBasicView('add') },
    { done: m.publish, label: t('Preview and publish'), run: () => b.setPreview(true) },
  ]
  const n = steps.filter((x) => x.done).length
  return (
    <motion.div layout className="mx-1 mb-3 overflow-hidden rounded-2xl bg-gradient-to-br from-accent/[0.14] to-accent/[0.04] p-3.5 ring-1 ring-accent/25">
      <div className="flex items-center gap-2">
        <Sparkles size={15} className="text-accent-soft" />
        <span className="flex-1 text-[13.5px] font-semibold text-ink-100">{n === steps.length ? t('Great, your site is ready!') : t('First steps')}</span>
        <span className="text-[11.5px] font-medium text-ink-400">
          {n}/{steps.length}
        </span>
        <button type="button" aria-label={t('Hide')} onClick={() => b.setMilestone('dismissed')} className="grid size-6 place-items-center rounded-md text-ink-400 hover:bg-white/10 hover:text-white">
          <X size={13} />
        </button>
      </div>
      <div className="mt-2.5 h-1 overflow-hidden rounded-full bg-white/10">
        <motion.div className="h-full rounded-full bg-accent" initial={false} animate={{ width: `${(n / steps.length) * 100}%` }} transition={spring} />
      </div>
      <div className="mt-2 space-y-0.5">
        {steps.map((st) => (
          <button
            key={st.label}
            type="button"
            onClick={st.run}
            className="flex h-8 w-full items-center gap-2.5 rounded-lg px-1.5 text-left text-[13px] transition-colors hover:bg-white/[0.06]"
          >
            {st.done ? <CircleCheck size={16} className="text-emerald-400" /> : <Circle size={16} className="text-ink-500" />}
            <span className={cn('flex-1', st.done ? 'text-ink-400 line-through decoration-ink-500/60' : 'text-ink-100')}>{st.label}</span>
            {!st.done && <ChevronRight size={14} className="text-ink-500" />}
          </button>
        ))}
      </div>
    </motion.div>
  )
}
