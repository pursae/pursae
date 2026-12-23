import { CornerDownRight } from 'lucide-react'
import { useState } from 'react'
import { getHref } from './sections'
import { getHost, type PopupChoice } from './host'
import { PagePicker } from './PagePicker'
import { normalizeHref, safeHref } from './rich'
import { useB } from './store'
import type { Section } from './types'
import { cn } from './ui'
import { t } from './i18n'

/** The address that opens a published popup (internal/server/webbuilder_popup.go wbPopupLinkRE). */
export const popupHref = (id: number) => `#wb-popup-${id}`
const POPUP = /^#wb-popup-\d+$/

/**
 * What the list shows for a link: a section or popup that exists is picked in the list, everything else
 * stays an address the user can type (an anchor on this page, "#", a popup that is gone).
 */
export function linkMode(href: string, sections: readonly Pick<Section, 'id'>[], popups: readonly PopupChoice[] = []): string {
  if (!href) return ''
  if (sections.some((s) => href === `#${s.id}`) || popups.some((p) => href === popupHref(p.id))) return href
  return 'url'
}

/** Links that leave the current page, so "open in a new tab" means something. */
const leaves = (href: string) => !!href && !/^(#|mailto:|tel:)/i.test(href) && !/^https?:\/\/$/i.test(href)

/** "Where does this button go?": a page or post, a section on this page, a popup or a web address. */
export function LinkField({ s, el, dense }: { s: Section; el: string; dense?: boolean }) {
  const b = useB()
  const [searching, setSearching] = useState(false)
  const href = getHref(s, el) ?? ''
  const { popups = [], searchContent } = getHost()
  const isItem = el.startsWith('items.')
  const set = (v: string) => {
    if (isItem) b.dispatch({ type: 'itemPatch', id: s.id, itemId: el.split('.')[1], patch: { href: v || undefined } })
    else b.dispatch({ type: 'content', id: s.id, key: `${el}Href`, value: v, label: t('Link changed') })
  }
  const targets = b.doc.sections.filter((x) => x.kind !== 'nav')
  const mode = searching ? 'page' : linkMode(href, targets, popups)
  const ctl = dense
    ? 'h-7 rounded-[5px] border border-white/[0.08] bg-ink-850 px-2 text-[11.5px] text-ink-100 outline-none focus:border-accent/70'
    : 'h-8 rounded-lg border border-white/[0.08] bg-ink-800 px-2 text-[12.5px] text-ink-100 outline-none focus:border-accent'
  return (
    <div className={cn('flex flex-wrap items-center gap-1.5', dense ? 'mt-0' : 'mt-1.5')}>
      <CornerDownRight size={13} className="shrink-0 text-ink-500" />
      <select
        value={mode}
        aria-label={t('Link')}
        onChange={(e) => {
          const v = e.target.value
          setSearching(v === 'page')
          if (v !== 'page') set(v === 'url' ? 'https://' : v)
        }}
        className={cn(ctl, 'min-w-0 flex-1')}
      >
        <option value="">{t('No link')}</option>
        {searchContent && <option value="page">{t('Page or post…')}</option>}
        <option value="url">{t('Web address…')}</option>
        <optgroup label={t('Go to a section on the page')}>
          {targets.map((x) => (
            <option key={x.id} value={`#${x.id}`}>
              {x.name}
            </option>
          ))}
        </optgroup>
        {popups.length > 0 && (
          <optgroup label={t('Open a popup')}>
            {popups.map((p) => (
              <option key={p.id} value={popupHref(p.id)}>
                {p.title || `#${p.id}`}
              </option>
            ))}
          </optgroup>
        )}
      </select>
      {mode === 'page' && (
        <div className="w-full">
          <PagePicker
            big={!dense}
            autoFocus
            onPick={(u) => {
              set(u)
              setSearching(false)
            }}
          />
        </div>
      )}
      {mode === 'url' && (
        <input
          value={href}
          aria-label={t('Address')}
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
      {mode === 'url' && POPUP.test(href) && <p className="w-full text-[11px] text-amber-300">{t('This popup is not published, so the link does nothing. Choose another one.')}</p>}
      {mode === 'url' && leaves(href) && (
        <label className={cn('flex w-full items-center gap-2 text-ink-300', dense ? 'text-[11.5px]' : 'text-[12.5px]')}>
          <input type="checkbox" checked={!!s.els?.[el]?.blank} onChange={(e) => b.dispatch({ type: 'elStyle', id: s.id, el, patch: { blank: e.target.checked || undefined } })} />
          {t('Open in a new tab')}
        </label>
      )}
    </div>
  )
}
