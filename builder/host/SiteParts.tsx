/**
 * "Site parts" in the editor: which parts of the site (header, footer, front page, single post …)
 * are made with the builder, shown where people design instead of in the admin's Theme Builder
 * list. A small button sits in the canvas's lower right corner; it opens a checklist where a part
 * that is ready opens in the editor and a missing one is created from its starter (the server's
 * links, Boot.site.parts, webbuilder_start.go wbSiteParts). Users who may not build templates get
 * no parts in the boot config and see nothing.
 */
import { useEffect, useRef, useState } from 'react'
import { Check, ChevronDown, CircleDashed, LayoutTemplate, PencilLine, Plus } from 'lucide-react'
import type { SitePart } from './contract'
import { t } from './i18n'


/** The part type's name in the editor's language (the server sends the English label). */
function partLabel(p: SitePart): string {
  const labels: Record<string, () => string> = {
    layout: () => t('Site Layout'),
    header: () => t('Header'),
    footer: () => t('Footer'),
    'front-page': () => t('Front Page'),
    'single-post': () => t('Single Post'),
    'single-page': () => t('Single Page'),
    archive: () => t('Archive'),
    'search-results': () => t('Search Results'),
    'error-404': () => t('404 Page'),
    'single-product': () => t('Single Product'),
    'product-archive': () => t('Product Archive'),
  }
  return labels[p.type]?.() ?? p.label
}

function Status({ p }: { p: SitePart }) {
  if (p.status === 'ready')
    return (
      <span className="inline-flex items-center gap-1 rounded-full bg-emerald-400/15 px-2 py-0.5 text-[11px] font-semibold text-emerald-300">
        <Check size={11} /> {t('Ready')}
      </span>
    )
  if (p.status === 'draft') return <span className="rounded-full bg-amber-400/15 px-2 py-0.5 text-[11px] font-semibold text-amber-300">{t('Draft')}</span>
  return <span className="rounded-full bg-white/10 px-2 py-0.5 text-[11px] font-semibold text-ink-300">{t('Not made yet')}</span>
}

export function SiteParts({ parts, currentId }: { parts: SitePart[]; currentId: number }) {
  const [open, setOpen] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const ready = parts.filter((p) => p.status === 'ready').length
  const missing = parts.length - ready
  // Starts closed (Round A follow-up): opening by itself covered the empty page's start cards; the
  // pill with its "2/8" count stays in view and opens the list on a click.
  useEffect(() => {
    if (!open) return
    const onDown = (e: PointerEvent) => {
      if (box.current && !box.current.contains(e.target as Node)) setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    document.addEventListener('pointerdown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])
  if (!parts.length) return null
  const all = missing === 0
  return (
    <div ref={box} className="pointer-events-auto fixed right-4 bottom-4 z-[60] flex flex-col items-end gap-2 text-ink-100 max-md:hidden">
      {open && (
        <div role="dialog" aria-label={t('Site parts')} className="w-[min(340px,calc(100vw-32px))] overflow-hidden rounded-xl border border-white/10 bg-ink-850 shadow-[0_20px_60px_-12px_rgba(0,0,0,.7)]">
          <div className="border-b border-white/10 px-4 py-3">
            <p className="text-[13.5px] font-semibold">{t('Site parts')}</p>
            <p className="mt-0.5 text-[12px] leading-snug text-ink-400">
              {all ? t('Every part of your site is designed. Click one to change it.') : t('Parts that are not made yet use a simple default look. Make one to design it yourself.')}
            </p>
          </div>
          <ul className="max-h-[50vh] overflow-y-auto py-1">
            {parts.map((p) => {
              const here = p.id === currentId
              return (
                <li key={p.type} className={'flex items-center gap-2.5 px-4 py-2 ' + (here ? 'bg-white/[0.04]' : '')}>
                  {p.status === 'ready' ? <Check size={15} className="shrink-0 text-emerald-300" /> : <CircleDashed size={15} className="shrink-0 text-ink-500" />}
                  <span className="min-w-0 flex-1 truncate text-[13px]">
                    {partLabel(p)}
                    {here && <span className="ml-1.5 text-[11px] text-ink-400">({t('open now')})</span>}
                  </span>
                  <Status p={p} />
                  {!here &&
                    (p.editUrl ? (
                      <a href={p.editUrl} title={t('Edit')} aria-label={t('Edit {part}', { part: partLabel(p) })} className="grid size-7 place-items-center rounded-md text-ink-300 hover:bg-white/5 hover:text-white">
                        <PencilLine size={14} />
                      </a>
                    ) : (
                      <a href={p.createUrl} title={t('Make it')} aria-label={t('Make {part}', { part: partLabel(p) })} className="grid size-7 place-items-center rounded-md text-accent-soft hover:bg-white/5 hover:text-white">
                        <Plus size={15} />
                      </a>
                    ))}
                </li>
              )
            })}
          </ul>
        </div>
      )}
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="inline-flex h-9 items-center gap-2 rounded-full border border-white/10 bg-ink-850 px-3.5 text-[12.5px] font-semibold shadow-[0_8px_30px_-8px_rgba(0,0,0,.6)] hover:border-white/20"
      >
        <LayoutTemplate size={15} className={all ? 'text-emerald-300' : 'text-amber-300'} />
        {t('Site parts')}
        <span className={'rounded-full px-1.5 text-[11px] ' + (all ? 'bg-emerald-400/15 text-emerald-300' : 'bg-amber-400/15 text-amber-300')}>
          {t('{ready} of {total}', { ready, total: parts.length })}
        </span>
        <ChevronDown size={14} className={'text-ink-400 transition ' + (open ? 'rotate-180' : '')} />
      </button>
    </div>
  )
}
