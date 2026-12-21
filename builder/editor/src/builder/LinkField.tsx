import { CornerDownRight } from 'lucide-react'
import { getHref } from './sections'
import { normalizeHref, safeHref } from './rich'
import { useB } from './store'
import type { Section } from './types'
import { cn } from './ui'
import { t } from './i18n'

/** "Where does this button go?": a section on the page or a web address. */
export function LinkField({ s, el, dense }: { s: Section; el: string; dense?: boolean }) {
  const b = useB()
  const href = getHref(s, el) ?? ''
  const isItem = el.startsWith('items.')
  const set = (v: string) => {
    if (isItem) b.dispatch({ type: 'itemPatch', id: s.id, itemId: el.split('.')[1], patch: { href: v || undefined } })
    else b.dispatch({ type: 'content', id: s.id, key: `${el}Href`, value: v, label: t('Link changed') })
  }
  const mode = !href ? '' : href.startsWith('#') ? href : 'url'
  const ctl = dense
    ? 'h-7 rounded-[5px] border border-white/[0.08] bg-ink-850 px-2 text-[11.5px] text-ink-100 outline-none focus:border-accent/70'
    : 'h-8 rounded-lg border border-white/[0.08] bg-ink-800 px-2 text-[12.5px] text-ink-100 outline-none focus:border-accent'
  return (
    <div className={cn('flex flex-wrap items-center gap-1.5', dense ? 'mt-0' : 'mt-1.5')}>
      <CornerDownRight size={13} className="shrink-0 text-ink-500" />
      <select value={mode} onChange={(e) => set(e.target.value === 'url' ? 'https://' : e.target.value)} className={cn(ctl, 'min-w-0 flex-1')}>
        <option value="">{t('No link')}</option>
        <optgroup label={t('Go to a section on the page')}>
          {b.doc.sections
            .filter((x) => x.kind !== 'nav')
            .map((x) => (
              <option key={x.id} value={`#${x.id}`}>
                {x.name}
              </option>
            ))}
        </optgroup>
        <option value="url">{t('Web address…')}</option>
      </select>
      {mode === 'url' && (
        <input
          value={href}
          onChange={(e) => set(e.target.value)}
          // "www.site.com", an e-mail address or a phone number become a working link when the field is left (patch 0052).
          onBlur={(e) => {
            const n = normalizeHref(e.target.value)
            if (n !== href && n !== 'https://') set(n)
          }}
          placeholder="https://"
          className={cn(ctl, 'w-full font-mono')}
        />
      )}
      {mode === 'url' && href && href !== 'https://' && !safeHref(normalizeHref(href)) && <p className="w-full text-[11px] text-amber-300">{t('This kind of link cannot be published. Use a web address (https://…), an e-mail address or a phone number.')}</p>}
    </div>
  )
}
