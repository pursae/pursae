import { Search } from 'lucide-react'
import { useEffect, useState } from 'react'
import { t } from './i18n'
import { getHost, type LinkTarget } from './host'
import { cn } from './ui'

/**
 * Pages and posts of the site by name (BuilderHost.searchContent), so a link can point at one: the link
 * field, the element editor's Link panel and Basic mode's address fields share it. `big` is Basic mode's
 * larger box.
 */
export function PagePicker({ onPick, big, autoFocus }: { onPick: (url: string) => void; big?: boolean; autoFocus?: boolean }) {
  const [q, setQ] = useState('')
  const [hits, setHits] = useState<LinkTarget[] | null>(null)
  useEffect(() => {
    const search = getHost().searchContent
    if (!search || q.trim().length < 2) return setHits(null)
    let off = false
    const tm = setTimeout(() => {
      search(q.trim())
        .then((r) => !off && setHits(r))
        .catch(() => !off && setHits([]))
    }, 250)
    return () => {
      off = true
      clearTimeout(tm)
    }
  }, [q])
  return (
    <div className={big ? 'mt-1.5 space-y-1.5' : 'space-y-1'}>
      <label className="relative block">
        <Search size={big ? 13 : 12} className={big ? 'absolute left-2.5 top-2.5 text-ink-500' : 'absolute left-2 top-2 text-ink-500'} />
        <input
          autoFocus={autoFocus}
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => e.stopPropagation()}
          placeholder={t('Search pages and posts')}
          aria-label={t('Search pages and posts')}
          className={cn('h-7 w-full rounded-[5px] border border-white/[0.08] bg-ink-850 px-2 text-[11.5px] text-ink-100 outline-none focus:border-accent/70', big ? 'h-9 rounded-lg pl-8' : 'pl-6')}
          data-wb-link-search=""
        />
      </label>
      {hits?.length === 0 && <p className="px-1 text-[11px] text-ink-500">{t('Nothing found. Try another word.')}</p>}
      {!!hits?.length && (
        <div className={cn('overflow-y-auto border border-white/[0.08]', big ? 'max-h-44 rounded-lg' : 'max-h-48 rounded-md')}>
          {hits.map((h) => (
            <button
              key={h.url}
              type="button"
              onClick={() => {
                onPick(h.url)
                setQ('')
              }}
              className="flex w-full items-center justify-between gap-2 px-2 py-1.5 text-left text-[11.5px] hover:bg-white/[0.06]"
            >
              <span className="truncate text-ink-100">{h.title || h.url}</span>
              <span className="shrink-0 font-mono text-[10px] text-ink-500">{h.url}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
