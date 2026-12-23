/**
 * The theme library dialog (theme-library.ts): a gallery of the ready-made themes, a confirmation
 * that says what the import will do (and asks replace / keep as drafts when the site already has
 * templates of the same types), the progress, and the result.
 *
 * Two skins: the editor's dark dialog, and on the admin screens (library frame: Theme Library,
 * Get Started) the WordPress admin look — square white boxes with #c3c4c7 edges on the admin grey,
 * growing with the document so the admin page scrolls, not the frame.
 */
import { createContext, useContext, useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { ArrowLeft, Check, Eye, Layers, LoaderCircle, Monitor, Plus, Search, Smartphone, Star, Tablet, X } from 'lucide-react'
import { t } from './i18n'
import { filterThemes, type ThemeCard, type ThemeLibraryController, type ThemePart } from './theme-library'
import { tl } from './theme-library-tr'

/** The library frame's "Start from a blank design" card (server boot, texts already translated). */
export interface BlankStart {
  url: string
  title: string
  text: string
  button: string
}

const DARK = {
  primary: 'inline-flex h-9 items-center justify-center gap-1.5 rounded-lg px-4 text-[13px] font-semibold outline-none transition focus-visible:ring-2 focus-visible:ring-accent/70 disabled:opacity-50 bg-accent text-white hover:brightness-110',
  secondary: 'inline-flex h-9 items-center justify-center gap-1.5 rounded-lg px-4 text-[13px] font-semibold outline-none transition focus-visible:ring-2 focus-visible:ring-accent/70 disabled:opacity-50 border border-white/15 text-ink-100 hover:bg-white/5',
  grid: 'grid grid-cols-1 gap-4 p-5 sm:grid-cols-2 lg:grid-cols-3',
  card: 'flex flex-col overflow-hidden rounded-xl border border-white/10 bg-ink-900',
  shotEmpty: 'grid place-items-center bg-ink-800 text-ink-500',
  shotBox: 'rounded-xl border border-white/10',
  title: 'text-ink-100',
  body: 'text-ink-200',
  muted: 'text-ink-400',
  faint: 'text-ink-500',
  error: 'text-red-300',
  ok: 'text-emerald-300',
  badge: 'rounded-full bg-emerald-400/15 px-2 py-0.5 text-[10.5px] font-semibold text-emerald-300',
  warnBox: 'rounded-lg border border-amber-400/40 bg-amber-400/5',
  warnTitle: 'text-amber-200',
  warnText: 'text-ink-300',
  note: 'rounded-lg border border-amber-400/30 bg-amber-400/10 text-amber-100',
  track: 'rounded-full bg-white/10',
  fill: 'rounded-full bg-accent',
  spin: 'text-accent-soft',
  field: 'h-9 rounded-lg border border-white/10 bg-white/5 px-3 text-[13px] text-ink-100 outline-none placeholder:text-ink-500 focus:border-accent',
  chip: 'h-8 rounded-full px-3 text-[12px] font-medium outline-none focus-visible:ring-2 focus-visible:ring-accent/70',
  chipOn: 'bg-accent text-white',
  chipOff: 'bg-white/5 text-ink-300 hover:bg-white/10',
}
type Skin = typeof DARK

const ADMIN_BTN = 'inline-flex min-h-8 items-center justify-center gap-1.5 rounded-none border px-3 text-[13px] leading-[2.15] no-underline outline-none focus-visible:shadow-[0_0_0_1px_#fff,0_0_0_3px_#2271b1] disabled:opacity-50'
const ADMIN: Skin = {
  primary: ADMIN_BTN + ' border-[#2271b1] bg-[#2271b1] text-white hover:border-[#135e96] hover:bg-[#135e96]',
  secondary: ADMIN_BTN + ' border-[#2271b1] bg-[#f6f7f7] text-[#2271b1] hover:border-[#0a4b78] hover:bg-[#f0f0f1] hover:text-[#0a4b78]',
  grid: 'grid grid-cols-1 gap-4 p-px sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4',
  card: 'flex flex-col rounded-none border border-[#c3c4c7] bg-white shadow-[0_1px_1px_rgba(0,0,0,.04)]',
  shotEmpty: 'grid place-items-center bg-[#f6f7f7] text-[#8c8f94]',
  shotBox: 'rounded-none border border-[#c3c4c7]',
  title: 'text-[#1d2327]',
  body: 'text-[#1d2327]',
  muted: 'text-[#50575e]',
  faint: 'text-[#646970]',
  error: 'text-[#d63638]',
  ok: 'text-[#008a20]',
  badge: 'rounded-none bg-[#edfaef] px-2 py-0.5 text-[11px] font-semibold text-[#008a20]',
  warnBox: 'rounded-none border border-[#dba617] bg-[#fcf9e8]',
  warnTitle: 'text-[#1d2327]',
  warnText: 'text-[#1d2327]',
  note: 'rounded-none border border-[#dba617] bg-[#fcf9e8] text-[#1d2327]',
  track: 'rounded-none bg-[#dcdcde]',
  fill: 'rounded-none bg-[#2271b1]',
  spin: 'text-[#2271b1]',
  field: 'h-8 rounded-none border border-[#8c8f94] bg-white px-2 text-[13px] text-[#2c3338] outline-none focus:border-[#2271b1] focus:shadow-[0_0_0_1px_#2271b1]',
  chip: 'h-8 rounded-none border px-3 text-[13px] outline-none focus-visible:shadow-[0_0_0_1px_#2271b1]',
  chipOn: 'border-[#2271b1] bg-[#2271b1] text-white',
  chipOff: 'border-[#c3c4c7] bg-white text-[#1d2327] hover:border-[#2271b1]',
}
const SkinContext = createContext<Skin>(DARK)
const useSkin = () => useContext(SkinContext)

function counts(card: ThemeCard): string {
  const parts = [t('{n} templates', { n: card.templates.length })]
  if (card.pages.length) parts.push(t('{n} pages', { n: card.pages.length }))
  if (card.menus) parts.push(t('{n} menus', { n: card.menus }))
  return parts.join(' · ')
}

function Shot({ card, className }: { card: ThemeCard; className: string }) {
  const k = useSkin()
  return card.screenshot ? (
    <img src={card.screenshot} alt="" loading="lazy" className={className + ' object-cover object-top'} />
  ) : (
    <div className={className + ' ' + k.shotEmpty}>
      <Layers size={28} />
    </div>
  )
}

function BlankCard({ blank }: { blank: BlankStart }) {
  const k = useSkin()
  return (
    <li className={k.card}>
      <a href={blank.url} target="_top" tabIndex={-1} aria-hidden="true" className={'aspect-[4/3] w-full border-b border-dashed border-[#c3c4c7] ' + k.shotEmpty}>
        <Plus size={34} strokeWidth={1.5} />
      </a>
      <div className="flex flex-1 flex-col gap-1.5 p-3.5">
        <h3 className={'text-[14px] font-semibold ' + k.title}>{blank.title}</h3>
        <p className={'text-[12.5px] leading-snug ' + k.muted}>{blank.text}</p>
        <a className={k.secondary + ' mt-auto'} href={blank.url} target="_top">
          {blank.button}
        </a>
      </div>
    </li>
  )
}

function Filters({ c, themes }: { c: ThemeLibraryController; themes: ThemeCard[] }) {
  const s = useSyncExternalStore(c.subscribe, c.getState, c.getState)
  const k = useSkin()
  const categories = [...new Set(themes.map((x) => x.category).filter((x): x is string => !!x))].sort((a, b) => a.localeCompare(b))
  const views = [
    ['all', t('All')],
    ['favorites', t('Favorites')],
    ['recent', t('Recently used')],
  ] as const
  return (
    <div className="flex flex-wrap items-center gap-2 px-5 pt-4" role="search">
      <label className="relative">
        <span className="sr-only">{t('Search themes')}</span>
        <Search size={14} className={'pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 ' + k.faint} />
        <input type="search" value={s.query} onChange={(e) => c.filter({ query: e.target.value })} placeholder={t('Search themes')} className={k.field + ' w-56'} style={{ paddingLeft: 30 }} />
      </label>
      {categories.length > 1 && (
        <select value={s.category} onChange={(e) => c.filter({ category: e.target.value })} aria-label={t('Category')} className={k.field}>
          <option value="">{t('All categories')}</option>
          {categories.map((x) => (
            <option key={x} value={x}>
              {x}
            </option>
          ))}
        </select>
      )}
      <div className="flex gap-1.5" role="group" aria-label={t('Show')}>
        {views.map(([id, label]) => (
          <button key={id} type="button" aria-pressed={s.view === id} onClick={() => c.filter({ view: id })} className={k.chip + ' ' + (s.view === id ? k.chipOn : k.chipOff)}>
            {label}
          </button>
        ))}
      </div>
    </div>
  )
}

const WIDTHS = { desktop: 1280, tablet: 820, mobile: 400 } as const

function Preview({ c, card }: { c: ThemeLibraryController; card: ThemeCard }) {
  const s = useSyncExternalStore(c.subscribe, c.getState, c.getState)
  const k = useSkin()
  const box = useRef<HTMLDivElement>(null)
  const [w, setW] = useState(0)
  useEffect(() => {
    if (!box.current) return
    const ro = new ResizeObserver(([e]) => setW(Math.floor(e.contentRect.width)))
    ro.observe(box.current)
    return () => ro.disconnect()
  }, [])
  const width = WIDTHS[s.device]
  const zoom = w ? Math.min(1, w / width) : 0
  const devices = [
    ['desktop', Monitor, t('Desktop')],
    ['tablet', Tablet, t('Tablet')],
    ['mobile', Smartphone, t('Mobile')],
  ] as const
  return (
    <div className="space-y-4 p-5">
      <div className="flex flex-wrap items-center gap-2">
        <button type="button" className={k.secondary} onClick={c.back}>
          <ArrowLeft size={14} /> {t('Back')}
        </button>
        {s.parts && (
          <select value={s.part} onChange={(e) => void c.showPart(e.target.value)} aria-label={t('Page to preview')} className={k.field}>
            {s.parts.map((p) => (
              <option key={p.type + p.key} value={p.key}>
                {p.label}
              </option>
            ))}
          </select>
        )}
        <div className="flex gap-1.5" role="group" aria-label={t('Preview device')}>
          {devices.map(([id, I, label]) => (
            <button key={id} type="button" aria-pressed={s.device === id} title={label} aria-label={label} onClick={() => c.setDevice(id)} className={k.chip + ' inline-flex items-center ' + (s.device === id ? k.chipOn : k.chipOff)}>
              <I size={14} />
            </button>
          ))}
        </div>
        <button type="button" className={k.primary + ' ml-auto'} onClick={() => c.select(card)}>
          {t('Choose what to import')}
        </button>
      </div>
      <p className={'text-[12px] ' + k.faint}>{t('Lists of posts and menus fill in with your own content after the import.')}</p>
      <div ref={box}>
        {s.message ? (
          <p role="alert" className={'p-8 text-center text-[13px] ' + k.error}>
            {s.message}
          </p>
        ) : s.html ? (
          <div className="mx-auto overflow-hidden bg-white" style={{ width: Math.floor(width * zoom) }} aria-hidden inert>
            <style>{s.html.css}</style>
            {/* Drawn by the editor's own renderer from a document the server validated without raw HTML. */}
            <div className="cv @container" style={{ width, zoom }} dangerouslySetInnerHTML={{ __html: s.html.html }} />
          </div>
        ) : (
          <p role="status" className={'p-8 text-center text-[13px] ' + k.muted}>
            {t('Loading the preview…')}
          </p>
        )}
      </div>
    </div>
  )
}

function Parts({ c, title, prefix, parts, skip }: { c: ThemeLibraryController; title: string; prefix: 't:' | 'p:'; parts: ThemePart[]; skip: ReadonlySet<string> }) {
  const all = parts.every((p) => !skip.has(prefix + p.key))
  return (
    <fieldset className="m-0 border-0 p-0">
      <legend className="mb-1 p-0 font-semibold">
        {title}{' '}
        <button type="button" className="ml-2 font-normal underline" onClick={() => parts.forEach((p) => c.togglePart(prefix + p.key, !all))}>
          {all ? t('Choose none') : t('Choose all')}
        </button>
      </legend>
      <div className="grid gap-x-4 gap-y-1 sm:grid-cols-2">
        {parts.map((p) => (
          <label key={p.key} className="flex items-center gap-2">
            <input type="checkbox" checked={!skip.has(prefix + p.key)} onChange={(e) => c.togglePart(prefix + p.key, e.target.checked)} /> {p.label}
          </label>
        ))}
      </div>
    </fieldset>
  )
}

function Gallery({ c, blank }: { c: ThemeLibraryController; blank?: BlankStart }) {
  const s = useSyncExternalStore(c.subscribe, c.getState, c.getState)
  const k = useSkin()
  if (s.loading && !s.data) return <p className={'p-8 text-center text-[13px] ' + k.muted}>{t('Loading themes…')}</p>
  const every = s.data?.themes ?? []
  const themes = filterThemes(every, s)
  const filtered = !!s.query.trim() || !!s.category || s.view !== 'all'
  const failed = s.error && !every.length ? <p role="alert" className={'p-8 text-center text-[13px] ' + k.muted}>{s.error}</p> : null
  if (!every.length && !blank) return failed ?? <p className={'p-8 text-center text-[13px] ' + k.muted}>{t('The library has no themes for Pursae Web Builder yet.')}</p>
  return (
    <>
      {every.length > 1 && <Filters c={c} themes={every} />}
      <ul className={k.grid + ' pt-4'}>
        {blank && !filtered && <BlankCard blank={blank} />}
        {themes.map((card) => (
          <li key={card.slug} className={k.card}>
            <div className="group/shot relative">
              <button type="button" className="block w-full cursor-pointer outline-none focus-visible:ring-2 focus-visible:ring-accent" disabled={!!card.error} onClick={() => void c.preview(card)} aria-label={t('Preview {name}', { name: card.name })}>
                <Shot card={card} className="aspect-[4/3] w-full" />
              </button>
              <button
                type="button"
                aria-pressed={s.favorites.includes(card.slug)}
                aria-label={t('Favorite: {name}', { name: card.name })}
                title={s.favorites.includes(card.slug) ? t('Remove from favorites') : t('Add to favorites')}
                onClick={() => c.toggleFavorite(card.slug)}
                className="absolute right-2 top-2 grid size-8 place-items-center rounded-full bg-black/55 text-white hover:bg-black/80"
              >
                <Star size={15} className={s.favorites.includes(card.slug) ? 'fill-amber-300 text-amber-300' : undefined} />
              </button>
            </div>
            <div className="flex flex-1 flex-col gap-1.5 p-3.5">
              <div className="flex items-center gap-2">
                <h3 className={'text-[14px] font-semibold ' + k.title}>{card.name}</h3>
                {card.imported && <span className={k.badge}>{card.update ? t('Update available: {v}', { v: card.version }) : t('Imported')}</span>}
              </div>
              <p className={'line-clamp-3 text-[12px] leading-snug ' + k.muted} title={card.description}>
                {card.style || card.description}
              </p>
              <p className={'text-[11.5px] ' + k.faint}>{counts(card)}</p>
              {card.error ? (
                <p className={'text-[11.5px] ' + k.error}>{card.error}</p>
              ) : (
                <div className="mt-auto flex gap-2">
                  <button type="button" className={k.secondary + ' flex-1'} onClick={() => void c.preview(card)}>
                    <Eye size={14} /> {t('Preview')}
                  </button>
                  <button type="button" className={k.primary + ' flex-1'} onClick={() => c.select(card)} aria-label={t('Import {name}', { name: card.name })}>
                    {t('Import')}
                  </button>
                </div>
              )}
            </div>
          </li>
        ))}
      </ul>
      {filtered && !themes.length && every.length > 0 && (
        <p role="status" className={'p-8 text-center text-[13px] ' + k.muted}>
          {s.view === 'favorites' && !s.query && !s.category ? t('Click the star on a theme to keep it here.') : t('No theme matches.')}{' '}
          <button type="button" className="underline" onClick={() => c.filter({ query: '', category: '', view: 'all' })}>
            {t('Show all themes')}
          </button>
        </p>
      )}
      {failed}
    </>
  )
}

function Confirm({ c, card }: { c: ThemeLibraryController; card: ThemeCard }) {
  const s = useSyncExternalStore(c.subscribe, c.getState, c.getState)
  const conflicts = c.conflicts(card)
  const k = useSkin()
  const chosen = c.chosen(card)
  const nothing = !chosen.templates.length && !chosen.pages.length
  return (
    <div className="grid gap-5 p-5 md:grid-cols-[260px_1fr]">
      <Shot card={card} className={'aspect-[4/3] w-full ' + k.shotBox} />
      <div className={'min-w-0 space-y-4 text-[13px] ' + k.body}>
        <div>
          <h3 className={'text-[16px] font-semibold ' + k.title}>{card.name}</h3>
          <p className={'mt-1 leading-snug ' + k.muted}>{card.description}</p>
          <p className={'mt-1 text-[12px] ' + k.faint}>
            {t('Version {v}', { v: card.version })}
            {card.imported && card.importedVersion ? ' · ' + t('You have version {v}', { v: card.importedVersion }) : ''}
          </p>
        </div>
        <div>
          <p className={'mb-1 text-[11.5px] font-semibold uppercase tracking-wide ' + k.faint}>{t('What you get')}</p>
          <div className="space-y-3">
            <Parts c={c} title={t('Templates')} prefix="t:" parts={card.templates} skip={s.skip} />
            {card.pages.length > 0 && <Parts c={c} title={t('Demo pages')} prefix="p:" parts={card.pages} skip={s.skip} />}
            {card.menus > 0 && s.mode === 'replace' && (
              <label className="flex items-center gap-2">
                <input type="checkbox" checked={s.menus} onChange={(e) => c.setMenus(e.target.checked)} /> {t('The theme’s menus, in the Primary and Footer menu locations')}
              </label>
            )}
            {card.images > 0 && <p className={k.muted}>{t('{n} demo images, added to your Media Library', { n: card.images })}</p>}
          </div>
        </div>
        {card.imported && (
          <p role="note" className={'px-3 py-2 text-[12.5px] ' + k.note}>
            {t('You imported this theme before. With “Replace”, importing a part again puts the theme’s design over your changes to that part. Leave out the parts you want to keep.')}
          </p>
        )}
        {card.requires && (
          <p role="alert" className={'px-3 py-2 text-[12.5px] ' + k.note}>
            {t('This theme needs Pursae {v} or newer. Update Pursae first.', { v: card.requires })}
          </p>
        )}
        {conflicts.length > 0 ? (
          <fieldset className={'space-y-2 p-3 ' + k.warnBox}>
            <legend className={'px-1 text-[12.5px] font-semibold ' + k.warnTitle}>{t('Your site already has templates')}</legend>
            <p className={'text-[12.5px] ' + k.warnText}>
              {t('Published today: {list}.', { list: conflicts.map((x) => (x.count > 1 ? `${x.label} (${x.count})` : x.label)).join(', ') })}
            </p>
            <label className="flex items-start gap-2">
              <input type="radio" name="wb-theme-mode" className="mt-1" checked={s.mode === 'replace'} onChange={() => c.setMode('replace')} />
              <span>
                <b>{t('Replace them')}</b> — {t('the theme’s templates go live; yours are disabled (not deleted) and stay in the Theme Builder.')}
              </span>
            </label>
            <label className="flex items-start gap-2">
              <input type="radio" name="wb-theme-mode" className="mt-1" checked={s.mode === 'keep'} onChange={() => c.setMode('keep')} />
              <span>
                <b>{t('Keep both')}</b> — {t('the theme’s templates are saved as drafts; nothing changes on your site until you publish them.')}
              </span>
            </label>
          </fieldset>
        ) : (
          <p className={k.muted}>{t('None of your published templates is replaced. Your posts, pages and settings stay as they are.')}</p>
        )}
        {card.store && s.data?.storeOn === false ? (
          <p role="note" className={'px-3 py-2 text-[12.5px] ' + k.note}>
            {tl('This theme includes a shop, but Pursae Commerce is off. Its shop links are left out of the menus; buttons in the design that lead to shop pages show “page not found” until you turn Pursae Commerce on under Plugins.')}
          </p>
        ) : (
          card.store && <p className={'text-[12px] ' + k.faint}>{t('Shop pages (products, cart, checkout) keep using Pursae Commerce; the theme only designs the header, footer and the pages around them.')}</p>
        )}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" className={k.secondary} onClick={c.back}>
            <ArrowLeft size={14} /> {t('Back')}
          </button>
          <button type="button" className={k.primary} disabled={nothing || !!card.requires} onClick={c.run}>
            {s.mode === 'keep' && conflicts.length > 0 ? t('Import as drafts') : t('Import theme')}
          </button>
        </div>
      </div>
    </div>
  )
}

function Working({ c }: { c: ThemeLibraryController }) {
  const s = useSyncExternalStore(c.subscribe, c.getState, c.getState)
  const k = useSkin()
  const pct = s.total ? Math.round((s.done / s.total) * 100) : 0
  return (
    <div className="space-y-4 p-10 text-center" role="status" aria-live="polite">
      <LoaderCircle size={26} className={'mx-auto animate-spin ' + k.spin} />
      <p className={'text-[13.5px] ' + k.title}>{s.step}</p>
      <div className={'mx-auto h-1.5 w-72 max-w-full overflow-hidden ' + k.track}>
        <div className={'h-full transition-[width] ' + k.fill} style={{ width: pct + '%' }} />
      </div>
      <p className={'text-[12px] ' + k.faint}>{t('Keep this window open until it is done.')}</p>
    </div>
  )
}

function Done({ c, page }: { c: ThemeLibraryController; page: boolean }) {
  const s = useSyncExternalStore(c.subscribe, c.getState, c.getState)
  const k = useSkin()
  const r = s.result
  if (!r || !s.selected) return null
  return (
    <div className={'space-y-4 p-8 text-[13px] ' + k.body}>
      <div className={'flex items-center gap-2 text-[15px] font-semibold ' + k.ok}>
        <Check size={18} /> {r.mode === 'keep' ? t('Saved as drafts') : t('{name} is live', { name: s.selected.name })}
      </div>
      <ul className="list-disc space-y-0.5 pl-5">
        {r.published > 0 && <li>{t('{n} templates published', { n: r.published })}</li>}
        {r.kept > 0 && <li>{t('{n} templates saved as drafts in the Theme Builder', { n: r.kept })}</li>}
        {r.pages > 0 && <li>{t('{n} demo pages published', { n: r.pages })}</li>}
        {r.menus > 0 && <li>{t('{n} menus created and assigned', { n: r.menus })}</li>}
        {r.media > 0 && <li>{t('{n} images added to the Media Library', { n: r.media })}</li>}
        {r.disabled.length > 0 && <li>{t('Disabled (you can enable them again): {list}', { list: r.disabled.join(', ') })}</li>}
      </ul>
      {r.broken.length > 0 && (
        <div role="status" className={'space-y-1.5 rounded-lg border border-amber-500/40 px-4 py-3 ' + k.body}>
          <p className="font-semibold">{tl('Some buttons and links lead to pages this site does not have:')}</p>
          <ul className="list-disc space-y-0.5 pl-5">
            {r.broken.map((b) => (
              <li key={b.edit}>
                {b.title}: {b.links.join(', ')}{' '}
                <a className="underline" href={b.edit} target="_blank" rel="noopener noreferrer">
                  {tl('Change the links')}
                </a>
              </li>
            ))}
          </ul>
          <p className={'text-[12px] ' + k.faint}>{tl('Import the theme’s missing pages too, make pages at these addresses, or change the links.')}</p>
        </div>
      )}
      <div className="flex flex-wrap justify-end gap-2">
        <button type="button" className={k.secondary} onClick={c.back}>
          {t('Back to the library')}
        </button>
        <a className={k.secondary} href={c.siteUrl()} target="_blank" rel="noopener noreferrer">
          {t('View the site')}
        </a>
        {page ? (
          // The admin screens (Theme Library, Get Started): open what was imported in the builder
          // (webbuilder_start.go picks the front page, the front-page template or the header).
          <a className={k.primary} href={c.editorUrl()}>
            {tl('Open in the editor')}
          </a>
        ) : (
          <button type="button" className={k.primary} onClick={c.close}>
            {t('Close')}
          </button>
        )}
      </div>
    </div>
  )
}

function Failed({ c }: { c: ThemeLibraryController }) {
  const s = useSyncExternalStore(c.subscribe, c.getState, c.getState)
  const k = useSkin()
  return (
    <div className={'space-y-4 p-8 text-[13px] ' + k.body}>
      <p role="alert" className={'font-semibold ' + k.error}>
        {t('The import stopped.')}
      </p>
      <p>{s.message}</p>
      <p className={k.muted}>{t('Nothing of the theme is live yet. Importing again picks up where it stopped; your own content was not changed.')}</p>
      <div className="flex justify-end gap-2">
        <button type="button" className={k.secondary} onClick={c.back}>
          {t('Back to the library')}
        </button>
        <button type="button" className={k.primary} onClick={c.run}>
          {t('Try again')}
        </button>
      </div>
    </div>
  )
}

export function ThemeLibraryDialog({ controller: c, page = false, blank }: { controller: ThemeLibraryController; page?: boolean; blank?: BlankStart }) {
  const s = useSyncExternalStore(c.subscribe, c.getState, c.getState)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (s.open && !page) box.current?.focus()
  }, [s.open, s.phase, page])
  if (!s.open) return null
  const title = s.selected && s.phase !== 'list' ? s.selected.name : t('Theme library')
  const phases = (
    <>
      {s.phase === 'list' && <Gallery c={c} blank={page ? blank : undefined} />}
      {s.phase === 'preview' && s.selected && <Preview c={c} card={s.selected} />}
      {s.phase === 'confirm' && s.selected && <Confirm c={c} card={s.selected} />}
      {s.phase === 'working' && <Working c={c} />}
      {s.phase === 'done' && <Done c={c} page={page} />}
      {s.phase === 'error' && <Failed c={c} />}
    </>
  )
  // On the admin screens (library frame) the gallery is part of the admin page: the admin look, no
  // header of its own (the screen has its title), and it grows with its content instead of scrolling.
  if (page) {
    return (
      <SkinContext.Provider value={ADMIN}>
        <div role="region" aria-label={title} className="min-h-full bg-[#f0f0f1] font-[-apple-system,BlinkMacSystemFont,'Segoe_UI',Roboto,Oxygen-Sans,Ubuntu,Cantarell,'Helvetica_Neue',sans-serif] text-[13px] text-[#1d2327]">
          {s.phase === 'list' ? (
            phases
          ) : (
            <div className="rounded-none border border-[#c3c4c7] bg-white shadow-[0_1px_1px_rgba(0,0,0,.04)]">
              <h2 className="m-0 border-b border-[#c3c4c7] px-5 py-3 text-[14px] font-semibold">{title}</h2>
              {phases}
            </div>
          )}
        </div>
      </SkinContext.Provider>
    )
  }
  const header = (
    <header className="flex shrink-0 items-center gap-3 border-b border-white/10 px-5 py-3.5">
      <Layers size={17} className="text-accent-soft" />
      <h2 className="flex-1 text-[15px] font-semibold">{title}</h2>
      {s.phase === 'list' && <p className="hidden text-[12px] text-ink-500 sm:block">{t('Ready-made full-site themes: header, footer and every page template')}</p>}
      <button type="button" aria-label={t('Close')} disabled={c.busy} onClick={c.close} className="grid size-7 place-items-center rounded-md text-ink-400 hover:bg-white/5 hover:text-white disabled:opacity-40">
        <X size={16} />
      </button>
    </header>
  )
  return (
    <div className="fixed inset-0 z-[90] flex items-center justify-center bg-black/55 p-6 backdrop-blur-[2px]" onMouseDown={() => c.close()}>
      <div
        ref={box}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        onMouseDown={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          if (e.key === 'Escape') c.close()
        }}
        className="flex max-h-[min(88vh,820px)] w-[min(960px,100%)] flex-col overflow-hidden rounded-2xl border border-white/10 bg-ink-850 text-ink-100 shadow-[0_30px_80px_-12px_rgba(0,0,0,.8)] outline-none"
      >
        {header}
        <div className="min-h-0 flex-1 overflow-y-auto">{phases}</div>
      </div>
    </div>
  )
}
