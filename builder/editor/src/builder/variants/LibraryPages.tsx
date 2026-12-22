import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { ArrowLeft, Bookmark, BookmarkPlus, Eye, Monitor, Smartphone, Star, Tablet, Trash2 } from 'lucide-react'
import { useB } from '../store'
import type { SavedComponent, Section } from '../types'
import { cn } from '../ui'
import { t } from '../i18n'
import { toggleFavorite } from './libraryLists'
import { demoPage, hasOwnContent, pageOutline, savedPageSections, type PageTemplate } from './pages'
import { PageView, Thumb } from './Preview'

/** The page templates of the design library and the large preview (patch 0057). */

export type LibDevice = 'desktop' | 'tablet' | 'mobile'
export const DEVICE_WIDTH: Record<LibDevice, number> = { desktop: 1280, tablet: 820, mobile: 400 }

/** Width of an element, kept up to date. */
export function useWidth<T extends HTMLElement>() {
  const ref = useRef<T>(null)
  const [w, setW] = useState(0)
  useEffect(() => {
    const node = ref.current
    if (!node) return
    const ro = new ResizeObserver(([e]) => setW(Math.floor(e.contentRect.width)))
    ro.observe(node)
    return () => ro.disconnect()
  }, [])
  return { ref, w }
}

export function DeviceSwitch({ value, onChange }: { value: LibDevice; onChange: (d: LibDevice) => void }) {
  return (
    <div role="group" aria-label={t('Preview device')} className="flex h-9 shrink-0 items-center rounded-lg bg-white/[0.05] p-0.5 ring-1 ring-white/[0.06]">
      {(
        [
          ['desktop', Monitor, t('Desktop')],
          ['tablet', Tablet, t('Tablet')],
          ['mobile', Smartphone, t('Mobile')],
        ] as const
      ).map(([d, I, l]) => (
        <button key={d} type="button" aria-pressed={value === d} title={t('{l} preview', { l })} onClick={() => onChange(d)} className={cn('flex h-8 items-center gap-1.5 rounded-md px-2.5 text-[12px] font-medium transition-colors', value === d ? 'bg-white/[0.1] text-white' : 'text-ink-400 hover:text-ink-100')}>
          <I size={14} /> <span className="hidden lg:inline">{l}</span>
        </button>
      ))}
    </div>
  )
}

/** Star and eye on a card; siblings of the card's own button. */
export function CardTools({ name, favorite, onFavorite, onPreview }: { name: string; favorite?: boolean; onFavorite?: () => void; onPreview?: () => void }) {
  const cls = 'grid size-7 place-items-center rounded-full bg-black/55 text-white shadow outline-none transition hover:bg-black/80 focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-accent'
  return (
    <div className="absolute right-2 top-2 z-[2] flex gap-1.5">
      {onPreview && (
        <button type="button" onClick={onPreview} title={t('Large preview')} aria-label={t('Large preview: {name}', { name })} className={cn(cls, 'opacity-0 group-hover/card:opacity-100')}>
          <Eye size={14} />
        </button>
      )}
      {onFavorite && (
        <button type="button" onClick={onFavorite} aria-pressed={!!favorite} title={favorite ? t('Remove from favorites') : t('Add to favorites')} aria-label={t('Favorite: {name}', { name })} className={cn(cls, !favorite && 'opacity-0 group-hover/card:opacity-100')}>
          <Star size={14} className={favorite ? 'fill-amber-300 text-amber-300' : undefined} />
        </button>
      )}
    </div>
  )
}

/** A whole page or one design, drawn at the chosen device's width; scrolls. */
export function LargePreview({ title, note, sections, device, onDevice, onBack, actions }: { title: string; note?: string; sections: Section[]; device: LibDevice; onDevice: (d: LibDevice) => void; onBack: () => void; actions: ReactNode }) {
  const b = useB()
  const { ref, w } = useWidth<HTMLDivElement>()
  const width = DEVICE_WIDTH[device]
  const k = w ? Math.min(1, w / width) : 0
  return (
    <div className="flex min-h-0 flex-1 flex-col" data-library-preview="">
      <header className="flex shrink-0 flex-wrap items-center gap-3 border-b border-white/[0.07] px-5 py-3">
        <button type="button" onClick={onBack} className="flex h-9 items-center gap-1.5 rounded-lg px-2.5 text-[13px] font-medium text-ink-300 hover:bg-white/[0.06] hover:text-white">
          <ArrowLeft size={15} /> {t('Back')}
        </button>
        <div className="min-w-0 flex-1">
          <h3 className="truncate text-[14px] font-semibold text-ink-100">{title}</h3>
          {note && <p className="truncate text-[11.5px] text-ink-500">{note}</p>}
        </div>
        <DeviceSwitch value={device} onChange={onDevice} />
        {actions}
      </header>
      <div className="scroll-thin min-h-0 flex-1 overflow-y-auto bg-ink-950/60 p-5">
        <div ref={ref}>
          {k > 0 && (
            <div className="mx-auto overflow-hidden rounded-lg bg-white shadow-2xl" style={{ width: Math.floor(width * k) }} aria-hidden inert>
              <PageView sections={sections} width={width} site={b.doc.site} style={{ zoom: k }} />
            </div>
          )}
        </div>
      </div>
    </div>
  )
}

export function PageActions({ onUse }: { onUse: (mode: 'add' | 'replace') => void }) {
  const b = useB()
  const main = 'h-9 rounded-lg bg-accent px-4 text-[13px] font-semibold text-white hover:brightness-110'
  if (!hasOwnContent(b.doc)) return <button type="button" onClick={() => onUse('replace')} className={main}>{t('Use this page')}</button>
  return (
    <>
      <button type="button" onClick={() => onUse('replace')} title={t('Your header and footer stay. You can undo this.')} className="h-9 rounded-lg px-4 text-[13px] font-semibold text-ink-100 ring-1 ring-white/15 hover:bg-white/[0.06]">
        {t('Replace the page content')}
      </button>
      <button type="button" onClick={() => onUse('add')} className={main}>{t('Add below the content')}</button>
    </>
  )
}

export type PagePick = { key?: string; name: string; note?: string; sections: Section[] }
export const pickOf = (p: PageTemplate): PagePick => ({ key: `page:${p.id}`, name: p.name, note: pageOutline(p), sections: demoPage(p) })

export function PageGrid({ picks, device, favorites, onOpen, onRemove }: { picks: PagePick[]; device: LibDevice; favorites: string[]; onOpen: (p: PagePick) => void; onRemove?: (i: number) => void }) {
  const b = useB()
  const { ref, w } = useWidth<HTMLDivElement>()
  const gap = 20
  const min = device === 'desktop' ? 260 : device === 'tablet' ? 220 : 176
  const cols = Math.max(1, Math.floor((w + gap) / (min + gap)))
  const cw = w ? Math.floor((w - gap * (cols - 1)) / cols) : 0
  return (
    <div ref={ref} className="grid" style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`, gap }}>
      {cw > 0 &&
        picks.map((p, i) => (
          <div key={p.key ?? i} className="group/card relative min-w-0">
            <button type="button" onClick={() => onOpen(p)} aria-label={t('Preview the page: {name}', { name: p.name })} className="block w-full overflow-hidden rounded-xl bg-white text-left outline-none ring-1 ring-white/10 transition hover:-translate-y-0.5 hover:ring-2 hover:ring-accent focus-visible:ring-2 focus-visible:ring-accent" style={{ height: Math.round(cw * 1.3) }}>
              <Thumb sections={p.sections} width={DEVICE_WIDTH[device]} frameW={cw} frameH={Math.round(cw * 1.3)} site={b.doc.site} />
            </button>
            {p.key && <CardTools name={p.name} favorite={favorites.includes(p.key)} onFavorite={() => toggleFavorite(p.key!)} />}
            {onRemove && (
              <button type="button" onClick={() => onRemove(i)} aria-label={t('Delete the page template: {name}', { name: p.name })} title={t('Delete')} className="absolute right-2 top-2 z-[2] grid size-7 place-items-center rounded-full bg-black/55 text-white opacity-0 outline-none transition hover:bg-red-600 focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-accent group-hover/card:opacity-100">
                <Trash2 size={13} />
              </button>
            )}
            <p className="mt-2 truncate px-0.5 text-[13px] font-medium text-ink-100">{p.name}</p>
            {p.note && <p className="truncate px-0.5 text-[11px] text-ink-500" title={p.note}>{p.note}</p>}
          </div>
        ))}
    </div>
  )
}

/** "Your page templates": the saved pages, and saving the open page as one. */
export function SavedPages({ saved, device, onOpen }: { saved: SavedComponent[]; device: LibDevice; onOpen: (p: PagePick) => void }) {
  const b = useB()
  const [name, setName] = useState<string | null>(null)
  const picks = useMemo(() => saved.map((c) => ({ name: c.name, sections: savedPageSections(c) })), [saved])
  const can = hasOwnContent(b.doc)
  const save = () => {
    if (name?.trim() && b.savePage(name.trim())) setName(null)
  }
  if (!can && !picks.length) return null
  return (
    <section className="mb-8" aria-label={t('Your page templates')}>
      <div className="mb-3 flex flex-wrap items-center gap-3">
        <h3 className="flex items-center gap-2 text-[12px] font-semibold uppercase tracking-[.08em] text-ink-400">
          <Bookmark size={13} /> {t('Your page templates')}
        </h3>
        {can && name === null && (
          <button type="button" onClick={() => setName(b.page.title || t('My page'))} className="flex h-8 items-center gap-1.5 rounded-lg px-3 text-[12px] font-medium text-ink-200 ring-1 ring-white/15 hover:bg-white/[0.06]">
            <BookmarkPlus size={14} /> {t('Save this page as a template')}
          </button>
        )}
        {name !== null && (
          <form
            className="flex items-center gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              save()
            }}
          >
            <input autoFocus maxLength={120} value={name} onChange={(e) => setName(e.target.value)} aria-label={t('Template name')} className="h-8 w-56 rounded-lg bg-white/[0.06] px-2.5 text-[12.5px] text-ink-100 outline-none ring-1 ring-white/10 focus:ring-accent" />
            <button type="submit" disabled={!name.trim()} className="h-8 rounded-lg bg-accent px-3 text-[12px] font-semibold text-white disabled:opacity-40">{t('Save')}</button>
            <button type="button" onClick={() => setName(null)} className="h-8 rounded-lg px-2 text-[12px] text-ink-400 hover:text-white">{t('Cancel')}</button>
          </form>
        )}
      </div>
      {picks.length > 0 && <PageGrid picks={picks} device={device} favorites={[]} onOpen={onOpen} onRemove={(i) => b.removeSaved(saved[i].id)} />}
    </section>
  )
}
