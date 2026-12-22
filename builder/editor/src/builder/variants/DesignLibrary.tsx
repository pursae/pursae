import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { motion } from 'motion/react'
import { Check, Files, History, LayoutTemplate, Palette, Search, Star, Store, SwatchBook, X, type LucideIcon } from 'lucide-react'
import { KINDS, isPinned, locate } from '../data'
import { useB } from '../store'
import type { Section, SectionKind } from '../types'
import { cn, ease } from '../ui'
import { LIBRARY, SECTORS, STYLE_TAGS, applyVariant, sectorLabel, tagLabel, tagList, createVariantSection, currentVariant, kindVariants, variantCount, variantDoc, variantLabel, type Sector, type StyleTag, type Variant } from './index'
import { closeLibrary, type LibraryState } from './libraryState'
import { PreviewCtx, Thumb } from './Preview'
import { frameOf, samplePage } from './samples'
import { hostTemplate } from '../host'
import { CardTools, DEVICE_WIDTH, DeviceSwitch, LargePreview, PageActions, PageGrid, SavedPages, pickOf, useWidth, type LibDevice, type PagePick } from './LibraryPages'
import { designKey, markUsed, toggleFavorite, useLibraryLists } from './libraryLists'
import { PAGE_CATS, PAGE_TEMPLATES, pageDoc, type PageCat } from './pages'
import { cloneSection } from '../data'
import { starterName } from '../dynamic/starters'
import { intlLocale, t } from '../i18n'

const norm = (t: string) => t.toLocaleLowerCase(intlLocale()).normalize('NFD').replace(/[\u0300-\u036f]/g, '')

type LibCat = SectionKind | 'themes' | 'pages' | 'favorites' | 'recent'
const ALL_CATS: LibCat[] = ['themes', 'pages', 'favorites', 'recent']
/** Templates that hold one part of a page: whole pages do not fit in them. */
const PART_TYPES = ['header', 'footer', 'popup', 'loop-item']

type Large = { page: PagePick } | { kind: SectionKind; v: Variant }

export default function DesignLibrary({ state }: { state: LibraryState }) {
  const b = useB()
  const { sections } = b.doc
  // The section being changed may sit in a container cell (patch 0046): new sections then go after its top-level section.
  const changingLoc = state.mode === 'change' ? locate(sections, state.sectionId) : undefined
  const changing = changingLoc?.s
  const [cat, setCat] = useState<LibCat>(state.kind ?? state.view ?? 'themes')
  const [q, setQ] = useState('')
  const [tag, setTag] = useState<StyleTag | null>(null)
  const [sector, setSector] = useState<Sector | null>(null)
  const [device, setDevice] = useState<LibDevice>('desktop')
  const [pageCat, setPageCat] = useState<PageCat | null>(null)
  const [large, setLarge] = useState<Large | null>(null)
  const backRef = useRef(false)
  backRef.current = !!large
  const { favorites, recent } = useLibraryLists()
  const withPages = state.mode === 'add' && !PART_TYPES.includes(hostTemplate()?.type ?? '')
  const search = useRef<HTMLInputElement>(null)

  useEffect(() => {
    search.current?.focus({ preventScroll: true })
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.stopPropagation()
      e.preventDefault()
      if (backRef.current) setLarge(null)
      else closeLibrary()
    }
    window.addEventListener('keydown', key, true)
    return () => window.removeEventListener('keydown', key, true)
  }, [])

  /** Section a click in `kind` restyles: the one being changed, or the page's only header / footer. */
  const targetOf = (kind: SectionKind): Section | undefined => {
    if (changing && changing.kind === kind) return changing
    if (isPinned(kind)) return sections.find((s) => s.kind === kind)
    return undefined
  }
  const insertAt = state.mode === 'add' ? state.index : changingLoc ? sections.indexOf(changingLoc.root) + 1 : undefined

  const usePage = (p: PagePick, mode: 'add' | 'replace') => {
    b.dispatch({ type: 'replace', doc: pageDoc(b.doc, p.sections.map((s) => cloneSection(s)), mode), label: t('Page template: {name}', { name: p.name }) })
    b.notify(t('Page template: {name}', { name: p.name }), { label: t('Undo'), run: () => b.dispatch({ type: 'undo' }) })
    b.select(null)
    if (p.key) markUsed(p.key)
    closeLibrary()
  }

  const apply = (kind: SectionKind, v: Variant) => {
    markUsed(designKey(kind, v.id))
    const target = targetOf(kind)
    if (target) {
      const next = variantDoc(b.doc, target.id, v.id)
      if (next) {
        b.dispatch({ type: 'replace', doc: next, label: variantLabel(kind, v.id) })
        b.notify(t('Design: {name}', { name: v.name }), { label: t('Undo'), run: () => b.dispatch({ type: 'undo' }) })
      }
      b.select({ sectionId: target.id }, { scroll: true })
    } else {
      const section = createVariantSection(kind, v.id)
      const index = isPinned(kind) ? (kind === 'nav' ? 0 : sections.length) : insertAt
      b.add({ kind, label: `${KINDS[kind].name} · ${v.name}`, section }, index)
    }
    closeLibrary()
  }

  const nq = norm(q.trim())
  const all = ALL_CATS.includes(cat)
  const pagesView = !nq && cat === 'pages'
  const list = cat === 'favorites' ? favorites : cat === 'recent' ? recent : null
  const themes = cat === 'themes' || !!list
  const inSector = (v: Variant) => !sector || !!v.sectors?.includes(sector)
  const sectorText = (v: Variant) => (v.sectors ?? []).map((x) => `${x} ${sectorLabel(x)}`).join(' ')
  const match = (k: SectionKind, v: Variant) => (!tag || v.tags.includes(tag)) && inSector(v) && (nq || !list || list.includes(designKey(k, v.id))) && (!nq || norm(`${v.name} ${v.blurb} ${v.tags.join(' ')} ${tagList(v, ' ')} ${sectorText(v)} ${v.id} ${KINDS[k].name}`).includes(nq))
  const groups = pagesView ? [] : (nq || themes ? LIBRARY : LIBRARY.filter((k) => k.kind === cat)).map((k) => ({ k, vs: k.variants.filter((v) => match(k.kind, v)) })).filter((g) => g.vs.length || (!nq && !themes))
  const pool = nq || all ? LIBRARY.flatMap((k) => k.variants) : kindVariants(cat as SectionKind)?.variants ?? []
  const counts = Object.fromEntries(STYLE_TAGS.map((t) => [t, pool.filter((v) => v.tags.includes(t) && inSector(v)).length]))
  const sectorCounts = Object.fromEntries(SECTORS.map((x) => [x, pool.filter((v) => v.sectors?.includes(x) && (!tag || v.tags.includes(tag))).length]))

  const pages = !withPages || tag || sector ? [] : PAGE_TEMPLATES.filter((p) => (nq ? norm(`${p.name} ${p.id}`).includes(nq) : list ? list.includes(`page:${p.id}`) : pagesView && (!pageCat || p.cat === pageCat)))
  const savedPages = withPages && pagesView && !pageCat ? b.savedPages : []

  const kindCat = all ? undefined : (cat as SectionKind)
  const target = kindCat && targetOf(kindCat)
  const context = !kindCat ? null : changing && kindCat === changing.kind
    ? t('You are changing the design of the “{name}” section · your texts and images are kept', { name: starterName(changing.name) })
    : target
      ? t('Applies to the {name} section on the page · content is kept', { name: KINDS[kindCat].name })
      : insertAt !== undefined && sections[insertAt - 1]
        ? t('The design you pick is added as a new {kind} section below “{after}”', { kind: KINDS[kindCat].name.toLocaleLowerCase(intlLocale()), after: sections[insertAt - 1].name })
        : t('The design you pick is added to the page as a new {kind} section', { kind: KINDS[kindCat].name.toLocaleLowerCase(intlLocale()) })

  return createPortal(
    <motion.div
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      transition={{ duration: 0.18 }}
      className="fixed inset-0 z-[85] bg-black/60 backdrop-blur-[2px]"
      onMouseDown={(e) => e.target === e.currentTarget && closeLibrary()}
    >
      <motion.div
        role="dialog"
        aria-modal="true"
        aria-labelledby="dl-title"
        initial={{ opacity: 0, y: 14, scale: 0.985 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        transition={{ duration: 0.3, ease }}
        className="absolute inset-3 mx-auto flex max-w-[1440px] overflow-hidden rounded-2xl border border-white/10 bg-ink-900 text-ink-200 shadow-[0_40px_120px_-20px_rgba(0,0,0,.8)] sm:inset-6"
      >
        <aside className="flex w-[216px] shrink-0 flex-col border-r border-white/[0.07] bg-ink-950/50">
          <div className="px-5 pb-4 pt-5">
            <div id="dl-title" className="flex items-center gap-2 text-[15px] font-semibold text-ink-100">
              <LayoutTemplate size={17} className="text-accent-soft" /> {t('Design library')}
            </div>
            <p className="mt-1 text-[12px] leading-snug text-ink-500">{variantCount()} {t('ready-made designs · they follow the site\'s color, font and corner settings')}</p>
          </div>
          <nav aria-label={t('Categories')} className="scroll-thin flex-1 space-y-px overflow-y-auto px-2 pb-3">
            {(
              [
                ['themes', SwatchBook, t('Themes'), variantCount()],
                ...(withPages ? [['pages', Files, t('Ready-made pages'), PAGE_TEMPLATES.length + b.savedPages.length] as const] : []),
                ['favorites', Star, t('Favorites'), favorites.length],
                ['recent', History, t('Recently used'), recent.length],
              ] as [LibCat, LucideIcon, string, number][]
            ).map(([id, I, label, n]) => {
              const on = !nq && cat === id
              return (
                <button
                  key={id}
                  type="button"
                  aria-current={on || undefined}
                  onClick={() => {
                    setCat(id)
                    setQ('')
                    setLarge(null)
                    if (id !== 'themes') {
                      setTag(null)
                      setSector(null)
                    }
                  }}
                  className={cn('flex h-9 w-full items-center gap-2.5 rounded-lg px-2.5 text-left text-[13px] outline-none transition-colors focus-visible:ring-2 focus-visible:ring-accent', on ? 'bg-white/[0.08] font-medium text-white' : 'text-ink-300 hover:bg-white/[0.04] hover:text-ink-100')}
                >
                  <I size={15} strokeWidth={1.8} className={on ? 'text-accent-soft' : 'text-ink-500'} />
                  <span className="flex-1 truncate">{label}</span>
                  <span className="text-[11px] tabular-nums text-ink-500">{n}</span>
                </button>
              )
            })}
            <div className="mx-2.5 my-2 h-px bg-white/[0.07]" />
            {LIBRARY.map((k) => {
              const I = KINDS[k.kind].icon
              const on = !nq && cat === k.kind
              return (
                <button
                  key={k.kind}
                  type="button"
                  aria-current={on || undefined}
                  onClick={() => {
                    setCat(k.kind)
                    setQ('')
                    setLarge(null)
                  }}
                  className={cn('flex h-9 w-full items-center gap-2.5 rounded-lg px-2.5 text-left text-[13px] outline-none transition-colors focus-visible:ring-2 focus-visible:ring-accent', on ? 'bg-white/[0.08] font-medium text-white' : 'text-ink-300 hover:bg-white/[0.04] hover:text-ink-100')}
                >
                  <I size={15} strokeWidth={1.8} className={on ? 'text-accent-soft' : 'text-ink-500'} />
                  <span className="flex-1 truncate">{KINDS[k.kind].name}</span>
                  {changing?.kind === k.kind && <span className="size-1.5 rounded-full bg-accent" title={t('Section being changed')} />}
                  <span className="text-[11px] tabular-nums text-ink-500">{sector ? k.variants.filter(inSector).length : k.variants.length}</span>
                </button>
              )
            })}
          </nav>
          <p className="border-t border-white/[0.07] px-5 py-3 text-[11px] leading-relaxed text-ink-500">{t('Applied with one click · undo with ⌘Z. Every element can be clicked and edited afterwards.')}</p>
        </aside>

        <main className="flex min-w-0 flex-1 flex-col">
          {large && (
            <PreviewCtx>
              {'page' in large ? (
                <LargePreview title={large.page.name} note={large.page.note} sections={large.page.sections} device={device} onDevice={setDevice} onBack={() => setLarge(null)} actions={<PageActions onUse={(mode) => usePage(large.page, mode)} />} />
              ) : (
                <LargePreview
                  title={`${KINDS[large.kind].name} · ${large.v.name}`}
                  note={large.v.blurb}
                  sections={samplePage(large.kind, large.v.id, b.doc)}
                  device={device}
                  onDevice={setDevice}
                  onBack={() => setLarge(null)}
                  actions={
                    <button type="button" onClick={() => apply(large.kind, large.v)} className="h-9 rounded-lg bg-accent px-4 text-[13px] font-semibold text-white hover:brightness-110">
                      {targetOf(large.kind) ? t('Apply') : t('Add')}
                    </button>
                  }
                />
              )}
            </PreviewCtx>
          )}
          <div className={cn('flex min-h-0 flex-1 flex-col', large && 'hidden')}>
          <header className="shrink-0 border-b border-white/[0.07] px-5 pb-3 pt-4">
            <div className="flex items-center gap-3">
              <label className="flex h-9 min-w-0 flex-1 items-center gap-2 rounded-lg bg-white/[0.05] px-3 ring-1 ring-white/[0.06] focus-within:ring-accent/70">
                <Search size={15} className="shrink-0 text-ink-500" />
                <input
                  ref={search}
                  value={q}
                  onChange={(e) => setQ(e.target.value)}
                  placeholder={t('Search designs · e.g. dark, e-commerce, newsletter, video…')}
                  aria-label={t('Search designs')}
                  className="h-full min-w-0 flex-1 bg-transparent text-[13px] text-ink-100 outline-none placeholder:text-ink-500"
                />
                {q && (
                  <button type="button" aria-label={t('Clear search')} onClick={() => setQ('')} className="grid size-5 place-items-center rounded text-ink-500 hover:text-white">
                    <X size={13} />
                  </button>
                )}
              </label>
              <DeviceSwitch value={device} onChange={setDevice} />
              <button type="button" aria-label={t('Close')} title={t('Close · Esc')} onClick={closeLibrary} className="grid size-9 shrink-0 place-items-center rounded-lg text-ink-400 transition-colors hover:bg-white/[0.07] hover:text-white">
                <X size={17} />
              </button>
            </div>
            {pagesView ? (
              <div className="mt-3 flex flex-wrap items-center gap-1.5" role="group" aria-label={t('Page type')}>
                <Chip on={!pageCat} onClick={() => setPageCat(null)} label={t('All')} n={PAGE_TEMPLATES.length} />
                {PAGE_CATS.map((x) => (
                  <Chip key={x.id} on={pageCat === x.id} onClick={() => setPageCat(pageCat === x.id ? null : x.id)} label={x.name} n={PAGE_TEMPLATES.filter((p) => p.cat === x.id).length} />
                ))}
              </div>
            ) : (
              <>
            <div className="mt-3 flex flex-wrap items-center gap-1.5" role="group" aria-label={t('Sector filter')}>
              <span className="mr-1 flex items-center gap-1.5 text-[11.5px] font-semibold uppercase tracking-[.08em] text-ink-500">
                <Store size={13} aria-hidden /> {t('Sector')}
              </span>
              <Chip on={!sector} onClick={() => setSector(null)} label={t('All')} n={pool.filter((v) => !tag || v.tags.includes(tag)).length} />
              {SECTORS.map((x) => (
                <Chip key={x} on={sector === x} disabled={!sectorCounts[x]} onClick={() => setSector(sector === x ? null : x)} label={sectorLabel(x)} n={sectorCounts[x]} />
              ))}
            </div>
            <div className="mt-2 flex flex-wrap items-center gap-1.5" role="group" aria-label={t('Style filter')}>
              <span className="mr-1 flex items-center gap-1.5 text-[11.5px] font-semibold uppercase tracking-[.08em] text-ink-500">
                <Palette size={13} aria-hidden /> {t('Style')}
              </span>
              <Chip on={!tag} onClick={() => setTag(null)} label={t('All')} n={pool.filter(inSector).length} />
              {STYLE_TAGS.map((t) => (
                <Chip key={t} on={tag === t} disabled={!counts[t]} onClick={() => setTag(tag === t ? null : t)} label={tagLabel(t)} n={counts[t]} />
              ))}
            </div>
              </>
            )}
            {pagesView && <p className="mt-3 text-[12px] text-ink-400">{t('Whole pages in your site’s colors and fonts. Click one to see it large, then add it.')}</p>}
            {!nq && cat === 'themes' && <p className="mt-3 text-[12px] text-ink-400">{t('Ready-made themes, grouped by section. Click to add; in an existing section, texts, buttons and images are kept.')}</p>}
            {!nq && context && <p className="mt-3 text-[12px] text-ink-400">{context}</p>}
          </header>

          <div className="scroll-thin min-h-0 flex-1 overflow-y-auto px-5 pb-8 pt-5">
            <PreviewCtx>
              {pagesView && withPages && !pageCat && <SavedPages saved={savedPages} device={device} onOpen={(page) => setLarge({ page })} />}
              {pages.length > 0 && (
                <section className="mb-8" aria-label={t('Ready-made pages')}>
                  <GroupTitle n={pages.length}>{t('Ready-made pages')}</GroupTitle>
                  <PageGrid picks={pages.map(pickOf)} device={device} favorites={favorites} onOpen={(page) => setLarge({ page })} />
                </section>
              )}
              {groups.map(({ k, vs }) => (
                <section key={k.kind} className="mb-8 last:mb-0" aria-label={KINDS[k.kind].name}>
                  {(nq || themes) && (
                    <GroupTitle n={vs.length}>{KINDS[k.kind].name}</GroupTitle>
                  )}
                  <Grid kind={k.kind} variants={vs} device={device} favorites={favorites} target={targetOf(k.kind)} onPick={(v) => apply(k.kind, v)} onPreview={(v) => setLarge({ kind: k.kind, v })} />
                </section>
              ))}
              {!pagesView && !pages.length && !groups.some((g) => g.vs.length) && (
                <div className="grid place-items-center py-24 text-center text-[13px] text-ink-400">
                  <Search size={22} className="mb-3 text-ink-600" />
                  {!nq && cat === 'favorites' ? t('Click the star on a design to keep it here.') : !nq && cat === 'recent' ? t('The designs you use appear here.') : t('No design matches this filter.')}
                  <button type="button" onClick={() => { setQ(''); setTag(null); setSector(null) }} className="mt-3 rounded-full bg-white/[0.07] px-3 py-1.5 text-[12px] font-medium text-ink-100 hover:bg-white/[0.12]">
                    {t('Clear filters')}
                  </button>
                </div>
              )}
            </PreviewCtx>
          </div>
          </div>
        </main>
      </motion.div>
    </motion.div>,
    document.body,
  )
}

function GroupTitle({ n, children }: { n: number; children: ReactNode }) {
  return (
    <h3 className="mb-3 flex items-center gap-2 text-[12px] font-semibold uppercase tracking-[.08em] text-ink-400">
      {children} <span className="font-normal normal-case tracking-normal text-ink-500">· {n}</span>
    </h3>
  )
}

function Chip({ on, label, n, disabled, onClick }: { on: boolean; label: string; n: number; disabled?: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      disabled={disabled}
      onClick={onClick}
      className={cn('flex h-7 items-center gap-1.5 rounded-full px-3 text-[12px] font-medium outline-none transition-colors focus-visible:ring-2 focus-visible:ring-accent disabled:opacity-30', on ? 'bg-accent text-white' : 'bg-white/[0.05] text-ink-300 hover:bg-white/[0.09] hover:text-white')}
    >
      {label}
      <span className={cn('text-[10.5px] tabular-nums', on ? 'text-white/70' : 'text-ink-500')}>{n}</span>
    </button>
  )
}

function Grid({ kind, variants, device, favorites, target, onPick, onPreview }: { kind: SectionKind; variants: Variant[]; device: LibDevice; favorites: string[]; target?: Section; onPick: (v: Variant) => void; onPreview: (v: Variant) => void }) {
  const b = useB()
  const { ref, w } = useWidth<HTMLDivElement>()
  const mobile = device === 'mobile'
  const f = { ...frameOf(kind, mobile), width: DEVICE_WIDTH[device] }
  const min = mobile ? 176 : kind === 'nav' || kind === 'banner' ? 420 : 300
  const gap = 20
  const cols = Math.max(1, Math.floor((w + gap) / (min + gap)))
  const cw = w ? Math.floor((w - gap * (cols - 1)) / cols) : 0
  const ch = Math.round(cw * f.ratio)
  const current = target ? currentVariant(target)?.id : undefined
  const pages = useMemo(() => new Map(variants.map((v) => [v.id, target ? [applyVariant(target, v.id), ...samplePage(kind, v.id, b.doc).slice(1)] : samplePage(kind, v.id, b.doc)])), [variants, target, kind, b.doc])
  return (
    <div ref={ref} className="grid" style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`, gap }}>
      {cw > 0 &&
        variants.map((v) => {
          const on = v.id === current
          return (
            <div key={v.id} className="group/card relative min-w-0">
              <CardTools name={v.name} favorite={favorites.includes(designKey(kind, v.id))} onFavorite={() => toggleFavorite(designKey(kind, v.id))} onPreview={() => onPreview(v)} />
              <button
                type="button"
                onClick={() => onPick(v)}
                title={v.blurb}
                aria-label={`${v.name} · ${on ? t('in use') : target ? t('apply') : t('add')}`}
                className={cn('group relative block w-full overflow-hidden rounded-xl bg-white text-left outline-none ring-1 transition-[box-shadow,transform] duration-200 hover:-translate-y-0.5 hover:ring-2 hover:ring-accent focus-visible:ring-2 focus-visible:ring-accent', on ? 'ring-2 ring-accent' : 'ring-white/10')}
                style={{ height: ch }}
              >
                <Thumb sections={pages.get(v.id)!} width={f.width} frameW={cw} frameH={ch} anchor={f.anchor} site={b.doc.site} />
                <span className="pointer-events-none absolute inset-x-0 bottom-0 flex items-end justify-end bg-gradient-to-t from-black/55 to-transparent p-2.5 opacity-0 transition-opacity duration-200 group-hover:opacity-100 group-focus-visible:opacity-100">
                  <span className="rounded-full bg-accent px-3 py-1 text-[11.5px] font-semibold text-white shadow-lg">{on ? t('In use') : target ? t('Apply') : t('Add')}</span>
                </span>
                {on && (
                  <span className="absolute left-2.5 top-2.5 flex items-center gap-1 rounded-full bg-accent px-2 py-0.5 text-[10.5px] font-semibold text-white shadow-lg">
                    <Check size={11} strokeWidth={3} /> {t('In use')}
                  </span>
                )}
              </button>
              <div className="mt-2 flex items-baseline justify-between gap-2 px-0.5">
                <span className="truncate text-[13px] font-medium text-ink-100">{v.name}</span>
                <span className="shrink-0 truncate text-[11px] text-ink-500">{tagList(v)}</span>
              </div>
            </div>
          )
        })}
    </div>
  )
}
