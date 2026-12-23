/**
 * The site settings dialog (site-settings.ts): site identity (title, tagline, site icon, logo), the
 * homepage (latest posts or a static page) and additional CSS, the settings the Customizer manages
 * while the builder is off. Also the "Site settings" row of the builder menu (BuilderHost.menuExtra).
 */
import { useEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { Check, ImagePlus, LoaderCircle, Settings2, X } from 'lucide-react'
import { t } from './i18n'
import { DEFAULT_BP, TOKEN_COLORS, TOKEN_FONTS, TOKEN_VALUES, isTokenColor, paletteSlug, type DesignTokens, type SiteImage, type SiteSettingsController, type TokenColor, type TokenFont, type TokenGroup } from './site-settings'

const COLOR_LABEL = (): Record<TokenColor, string> => ({ primary: t('Primary'), secondary: t('Secondary'), accent: t('Accent'), text: t('Text'), background: t('Background') })
const FONT_LABEL = (): Record<TokenFont, string> => ({ heading: t('Headings'), body: t('Body text') })
const HEX6 = /^#[0-9a-fA-F]{6}$/

const BTN = 'inline-flex h-9 items-center justify-center gap-1.5 rounded-lg px-4 text-[13px] font-semibold outline-none transition focus-visible:ring-2 focus-visible:ring-accent/70 disabled:opacity-50'
const PRIMARY = BTN + ' bg-accent text-white hover:brightness-110'
const SECONDARY = BTN + ' border border-white/15 text-ink-100 hover:bg-white/5'
const FIELD = 'h-9 w-full rounded-lg border border-white/12 bg-ink-900 px-3 text-[13px] text-ink-100 outline-none placeholder:text-ink-500 focus:border-accent focus-visible:ring-2 focus-visible:ring-accent/40 aria-invalid:border-red-400'
const LABEL = 'mb-1.5 block text-[12px] font-semibold text-ink-200'
const HINT = 'mt-1 text-[11.5px] leading-snug text-ink-500'
const SECTION = 'space-y-4 border-b border-white/10 px-5 py-5 last:border-b-0'

/** The row of the builder menu that opens the dialog. */
export function SiteSettingsMenuRow({ controller, close }: { controller: SiteSettingsController; close: () => void }) {
  return (
    <button
      type="button"
      role="menuitem"
      onClick={() => {
        close()
        controller.open()
      }}
      className="flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-[12.5px] font-medium text-ink-100 outline-none hover:bg-white/[0.07] focus-visible:bg-white/[0.07]"
    >
      <Settings2 size={14} className="text-ink-300" />
      {t('Site settings')}
    </button>
  )
}

const GROUP_LABEL = (): Record<TokenGroup, string> => ({
  heading: t('All headings'),
  paragraph: t('All paragraphs'),
  link: t('Links in text'),
  button: t('All buttons'),
  text: t('Text sizes'),
  space: t('Spacing scale'),
  size: t('Widths'),
  radius: t('Corner radius'),
  shadow: t('Shadows'),
})
const VALUE_LABEL = (): Record<string, string> => ({
  'h-color': t('Color'),
  'h-scale': t('Size factor'),
  'h-weight': t('Weight'),
  'h-leading': t('Line height'),
  'h-tracking': t('Letter spacing'),
  'h-transform': t('Letter case'),
  'p-size': t('Size'),
  'p-leading': t('Line height'),
  'a-color': t('Color'),
  'a-decoration': t('Underline'),
  'btn-radius': t('Corner radius'),
  'btn-weight': t('Weight'),
  'btn-size': t('Text size'),
  'btn-transform': t('Letter case'),
  narrow: t('Narrow'),
  content: t('Content'),
  wide: t('Wide'),
})
const EXAMPLE: Record<string, string> = { text: '18px', space: '24px', size: '1160px', radius: '12px', shadow: '0 8px 24px rgba(0,0,0,.12)', 'h-color': '#121418', 'h-scale': '1.1', 'h-leading': '1.1', 'h-tracking': '-0.02em', 'p-size': '17px', 'p-leading': '1.6', 'a-color': 'var(--wb-color-primary)', 'btn-radius': '999px', 'btn-size': '15px' }
const CHOICES: Record<string, string[]> = {
  weight: ['300', '400', '500', '600', '700', '800', '900'],
  transform: ['none', 'uppercase', 'lowercase', 'capitalize'],
  decoration: ['none', 'underline'],
}

/** The site's own colours, the global text, link and button styles, the scales and the breakpoints. */
function TokenGroups({ tokens, edit }: { tokens: DesignTokens; edit: (t: DesignTokens) => void }) {
  const [name, setName] = useState('')
  const palette = tokens.palette ?? {}
  const values = tokens.values ?? {}
  const bp = tokens.breakpoints ?? DEFAULT_BP
  const slug = paletteSlug(name)
  const free = !!slug && !(slug in palette) && !(TOKEN_COLORS as readonly string[]).includes(slug) && Object.keys(palette).length < 24
  const setColor = (k: string, v: string | null) => {
    const next = { ...palette }
    if (v === null) delete next[k]
    else next[k] = v
    edit({ ...tokens, palette: next })
  }
  const add = () => {
    if (!free) return
    setColor(slug, '#4058e3')
    setName('')
  }
  const field = (key: string) => {
    const [group, rest] = [key.split('-')[0], key.slice(key.indexOf('-') + 1)]
    const set = (v: string) => edit({ ...tokens, values: { ...values, [key]: v } })
    const id = `wb-tokval-${key}`
    return (
      <div key={key}>
        <label className={LABEL} htmlFor={id}>
          {VALUE_LABEL()[key] ?? VALUE_LABEL()[rest] ?? rest.toUpperCase()}
        </label>
        {CHOICES[rest] ? (
          <select id={id} className={FIELD} value={values[key] ?? ''} onChange={(e) => set(e.target.value)}>
            <option value="">{t('Not set')}</option>
            {CHOICES[rest].map((o) => (
              <option key={o} value={o}>
                {o}
              </option>
            ))}
          </select>
        ) : (
          <input id={id} className={FIELD} value={values[key] ?? ''} placeholder={EXAMPLE[key] ?? EXAMPLE[group]} spellCheck={false} onChange={(e) => set(e.target.value)} />
        )}
      </div>
    )
  }
  return (
    <div className="space-y-2" data-wb-token-groups="">
      <Fold title={t('Color palette')} count={Object.keys(palette).length}>
        {Object.keys(palette)
          .sort()
          .map((k) => (
            <div key={k} className="flex items-center gap-2">
              <input type="color" aria-label={k} className="h-9 w-10 shrink-0 cursor-pointer rounded-lg border border-white/12 bg-ink-900" value={HEX6.test(palette[k]) ? palette[k] : '#000000'} onChange={(e) => setColor(k, e.target.value)} />
              <span className="min-w-0 flex-1 truncate text-[13px] text-ink-100">{k}</span>
              <input aria-label={t('Value of {name}', { name: k })} className={FIELD + ' !w-32'} value={palette[k]} spellCheck={false} aria-invalid={(!!palette[k].trim() && !isTokenColor(palette[k])) || undefined} onChange={(e) => setColor(k, e.target.value)} />
              <button type="button" aria-label={t('Remove {name}', { name: k })} className="grid size-8 shrink-0 place-items-center rounded-lg text-ink-400 hover:bg-white/5 hover:text-ink-100" onClick={() => setColor(k, null)}>
                <X size={14} />
              </button>
            </div>
          ))}
        <div className="flex gap-2">
          <input aria-label={t('New color name')} className={FIELD} value={name} placeholder={t('New color name')} maxLength={40} onChange={(e) => setName(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && (e.preventDefault(), add())} />
          <button type="button" className={SECONDARY} disabled={!free} onClick={add}>
            {t('Add')}
          </button>
        </div>
      </Fold>
      {(['heading', 'paragraph', 'link', 'button', 'text', 'space', 'size', 'radius', 'shadow'] as TokenGroup[]).map((g) => (
        <Fold key={g} title={GROUP_LABEL()[g]} count={TOKEN_VALUES[g].filter((k) => values[k]).length}>
          <div className={g === 'shadow' ? 'grid gap-3' : 'grid grid-cols-2 gap-3 sm:grid-cols-3'}>{TOKEN_VALUES[g].map(field)}</div>
        </Fold>
      ))}
      <Fold title={t('Breakpoints')} count={bp.tablet !== DEFAULT_BP.tablet || bp.mobile !== DEFAULT_BP.mobile ? 1 : 0}>
        <div className="grid grid-cols-2 gap-3">
          {(['tablet', 'mobile'] as const).map((d) => (
            <div key={d}>
              <label className={LABEL} htmlFor={`wb-bp-${d}`}>
                {d === 'tablet' ? t('Tablet up to (px)') : t('Mobile up to (px)')}
              </label>
              <input
                id={`wb-bp-${d}`}
                type="number"
                min={d === 'tablet' ? 768 : 390}
                max={d === 'tablet' ? 1439 : 767}
                className={FIELD}
                value={bp[d] || ''}
                onChange={(e) => edit({ ...tokens, breakpoints: { ...bp, [d]: Math.round(Number(e.target.value)) || 0 } })}
              />
            </div>
          ))}
        </div>
        <p className={HINT}>{t('Tablet 768 to 1439, mobile 390 to 767. They apply to device styles and to parts hidden on a device; the ready-made layouts keep their own.')}</p>
      </Fold>
    </div>
  )
}

function Fold({ title, count, children }: { title: string; count: number; children: ReactNode }) {
  return (
    <details className="rounded-lg border border-white/10">
      <summary className="flex cursor-pointer items-center gap-2 rounded-lg px-3 py-2 text-[13px] font-semibold text-ink-100 outline-none focus-visible:ring-2 focus-visible:ring-accent/60">
        {title}
        {count > 0 && <span className="rounded-full bg-accent/20 px-1.5 text-[11px] text-ink-200">{count}</span>}
      </summary>
      <div className="space-y-3 border-t border-white/10 p-3">{children}</div>
    </details>
  )
}

function ImageField({ label, hint, image, onPick, onClear, canPick, wide }: { label: string; hint: string; image: SiteImage | null; onPick: () => void; onClear: () => void; canPick: boolean; wide?: boolean }) {
  return (
    <div>
      <span className={LABEL}>{label}</span>
      <div className="flex items-center gap-3">
        <div className={'grid shrink-0 place-items-center overflow-hidden rounded-lg border border-white/10 bg-ink-900 ' + (wide ? 'h-14 w-32' : 'size-14')}>
          {image ? <img src={image.url} alt="" className="max-h-full max-w-full object-contain" /> : <ImagePlus size={18} className="text-ink-500" />}
        </div>
        <div className="flex flex-wrap gap-2">
          {canPick && (
            <button type="button" className={SECONDARY + ' h-8 px-3 text-[12.5px]'} onClick={onPick}>
              {image ? t('Change') : t('Select')}
            </button>
          )}
          {image && (
            <button type="button" className={SECONDARY + ' h-8 px-3 text-[12.5px]'} onClick={onClear}>
              {t('Remove')}
            </button>
          )}
        </div>
      </div>
      <p className={HINT}>{hint}</p>
    </div>
  )
}

function Form({ c }: { c: SiteSettingsController }) {
  const s = useSyncExternalStore(c.subscribe, c.getState, c.getState)
  const { data, draft } = s
  if (s.loading && !data) return <p className="p-8 text-center text-[13px] text-ink-400">{t('Loading settings…')}</p>
  if (!data || !draft) return <p role="alert" className="p-8 text-center text-[13px] text-ink-300">{s.error}</p>
  const staticFront = draft.show_on_front === 'page'
  const brand = String(data.site_style?.brand ?? '')
  return (
    <div>
      <section className={SECTION} aria-labelledby="wb-site-identity">
        <h3 id="wb-site-identity" className="text-[13px] font-semibold uppercase tracking-wide text-ink-400">
          {t('Site identity')}
        </h3>
        <div>
          <label className={LABEL} htmlFor="wb-site-title">
            {t('Site title')}
          </label>
          <input id="wb-site-title" className={FIELD} value={draft.blogname} maxLength={200} onChange={(e) => c.edit({ blogname: e.target.value })} />
        </div>
        <div>
          <label className={LABEL} htmlFor="wb-site-tagline">
            {t('Tagline')}
          </label>
          <input id="wb-site-tagline" className={FIELD} value={draft.blogdescription} maxLength={300} onChange={(e) => c.edit({ blogdescription: e.target.value })} />
          <p className={HINT}>{t('In a few words, explain what this site is about.')}</p>
        </div>
        {data.supports_logo && (
          <ImageField
            wide
            label={t('Logo')}
            hint={t('Shown by the header of your theme.')}
            image={draft.custom_logo}
            canPick={c.canPick}
            onPick={() => void c.pick('custom_logo')}
            onClear={() => c.edit({ custom_logo: null })}
          />
        )}
        <ImageField
          label={t('Site icon')}
          hint={t('The icon in browser tabs and bookmarks. It should be square, at least 512 × 512 pixels.')}
          image={draft.site_icon}
          canPick={c.canPick}
          onPick={() => void c.pick('site_icon')}
          onClear={() => c.edit({ site_icon: null })}
        />
      </section>

      <section className={SECTION} aria-labelledby="wb-site-home">
        <h3 id="wb-site-home" className="text-[13px] font-semibold uppercase tracking-wide text-ink-400">
          {t('Homepage')}
        </h3>
        <fieldset className="space-y-2">
          <legend className="sr-only">{t('Your homepage displays')}</legend>
          <label className="flex items-center gap-2 text-[13px] text-ink-100">
            <input type="radio" name="wb-show-on-front" checked={!staticFront} onChange={() => c.edit({ show_on_front: 'posts' })} />
            {t('Your latest posts')}
          </label>
          <label className="flex items-center gap-2 text-[13px] text-ink-100">
            <input type="radio" name="wb-show-on-front" checked={staticFront} onChange={() => c.edit({ show_on_front: 'page' })} />
            {t('A static page')}
          </label>
        </fieldset>
        {staticFront && (
          <div className="grid gap-4 sm:grid-cols-2">
            <div>
              <label className={LABEL} htmlFor="wb-page-front">
                {t('Homepage')}
              </label>
              <select id="wb-page-front" className={FIELD} value={draft.page_on_front} onChange={(e) => c.edit({ page_on_front: Number(e.target.value) })}>
                <option value={0}>{t('— Select —')}</option>
                {data.pages.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.title || t('(no title)')}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className={LABEL} htmlFor="wb-page-posts">
                {t('Posts page')}
              </label>
              <select id="wb-page-posts" className={FIELD} value={draft.page_for_posts} onChange={(e) => c.edit({ page_for_posts: Number(e.target.value) })}>
                <option value={0}>{t('— Select —')}</option>
                {data.pages.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.title || t('(no title)')}
                  </option>
                ))}
              </select>
            </div>
          </div>
        )}
      </section>

      <section className={SECTION} aria-labelledby="wb-site-tokens">
        <h3 id="wb-site-tokens" className="text-[13px] font-semibold uppercase tracking-wide text-ink-400">
          {t('Color and font variables (CSS)')}
        </h3>
        <p className={HINT}>
          {t('Variables for your own CSS and for color and font fields. Ready-made sections do not use them: their color is the brand color in Studio › Globals.')}
          {brand && (
            <span className="mt-1 flex items-center gap-1.5">
              <span aria-hidden className="size-3 rounded-full border border-white/20" style={{ background: brand }} /> {t('Brand color of the site: {color}', { color: brand })}
            </span>
          )}
        </p>
        <div className="grid gap-3 sm:grid-cols-2">
          {TOKEN_COLORS.map((k) => {
            const v = draft.tokens.colors[k] ?? ''
            const setColor = (x: string) => c.edit({ tokens: { ...draft.tokens, colors: { ...draft.tokens.colors, [k]: x } } })
            return (
              <div key={k}>
                <label className={LABEL} htmlFor={`wb-token-${k}`}>
                  {COLOR_LABEL()[k]} <code className="font-mono text-[11px] text-ink-500">--wb-color-{k}</code>
                </label>
                <div className="flex gap-2">
                  <input type="color" aria-label={COLOR_LABEL()[k]} className="h-9 w-10 shrink-0 cursor-pointer rounded-lg border border-white/12 bg-ink-900" value={HEX6.test(v) ? v : k === 'primary' && HEX6.test(brand) ? brand : '#000000'} onChange={(e) => setColor(e.target.value)} />
                  <input id={`wb-token-${k}`} className={FIELD} value={v} placeholder={k === 'primary' && brand ? t('Empty: the brand color') : '#2271b1'} spellCheck={false} aria-invalid={(!!v.trim() && !isTokenColor(v)) || undefined} onChange={(e) => setColor(e.target.value)} />
                </div>
              </div>
            )
          })}
          {TOKEN_FONTS.map((k) => (
            <div key={k}>
              <label className={LABEL} htmlFor={`wb-token-font-${k}`}>
                {FONT_LABEL()[k]} <code className="font-mono text-[11px] text-ink-500">--wb-font-{k}</code>
              </label>
              <input
                id={`wb-token-font-${k}`}
                className={FIELD}
                value={draft.tokens.fonts[k] ?? ''}
                placeholder="Inter, sans-serif"
                spellCheck={false}
                onChange={(e) => c.edit({ tokens: { ...draft.tokens, fonts: { ...draft.tokens.fonts, [k]: e.target.value } } })}
              />
            </div>
          ))}
        </div>
        {draft.tokens.values && <TokenGroups tokens={draft.tokens} edit={(tokens) => c.edit({ tokens })} />}
        <p className={HINT}>{t('Use them in any color, font or CSS field as var(--wb-color-primary) or var(--wb-font-heading); changing a value here updates every place that uses the variable.')}</p>
      </section>

      <section className={SECTION} aria-labelledby="wb-site-css">
        <h3 id="wb-site-css" className="text-[13px] font-semibold uppercase tracking-wide text-ink-400">
          {t('Additional CSS')}
        </h3>
        <div>
          <label className="sr-only" htmlFor="wb-site-css-text">
            {t('Additional CSS')}
          </label>
          <textarea
            id="wb-site-css-text"
            spellCheck={false}
            rows={8}
            value={draft.custom_css}
            onChange={(e) => c.edit({ custom_css: e.target.value })}
            className="w-full resize-y rounded-lg border border-white/12 bg-ink-900 p-3 font-mono text-[12.5px] leading-relaxed text-ink-100 outline-none focus:border-accent focus-visible:ring-2 focus-visible:ring-accent/40"
          />
          <p className={HINT}>{t('CSS added here applies to your whole site.')}</p>
        </div>
      </section>
    </div>
  )
}

export function SiteSettingsDialog({ controller: c }: { controller: SiteSettingsController }) {
  const s = useSyncExternalStore(c.subscribe, c.getState, c.getState)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (s.open) box.current?.focus()
  }, [s.open])
  if (!s.open) return null
  const dirty = c.dirty
  return (
    <div className="fixed inset-0 z-[90] flex items-center justify-center bg-black/55 p-6 backdrop-blur-[2px]" onMouseDown={() => c.close()}>
      <div
        ref={box}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-label={t('Site settings')}
        onMouseDown={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          if (e.key === 'Escape') c.close()
        }}
        className="flex max-h-[min(88vh,760px)] w-[min(640px,100%)] flex-col overflow-hidden rounded-2xl border border-white/10 bg-ink-850 text-ink-100 shadow-[0_30px_80px_-12px_rgba(0,0,0,.8)] outline-none"
      >
        <header className="flex shrink-0 items-center gap-3 border-b border-white/10 px-5 py-3.5">
          <Settings2 size={17} className="text-accent-soft" />
          <h2 className="flex-1 text-[15px] font-semibold">{t('Site settings')}</h2>
          <button type="button" aria-label={t('Close')} disabled={s.saving} onClick={c.close} className="grid size-7 place-items-center rounded-md text-ink-400 hover:bg-white/5 hover:text-white disabled:opacity-40">
            <X size={16} />
          </button>
        </header>
        <div className="min-h-0 flex-1 overflow-y-auto">
          <Form c={c} />
        </div>
        <footer className="flex shrink-0 items-center gap-3 border-t border-white/10 px-5 py-3">
          <p role={s.error ? 'alert' : 'status'} className={'min-w-0 flex-1 text-[12.5px] ' + (s.error ? 'text-red-300' : 'text-emerald-300')}>
            {s.data && s.error ? s.error : s.saved ? (s.savedTokens ? t('Saved. Every place that uses the variables has changed; ready-made sections keep the brand color.') : t('Saved. The changes are live.')) : ''}
          </p>
          <button type="button" className={SECONDARY} onClick={c.close} disabled={s.saving}>
            {t('Close')}
          </button>
          <button type="button" className={PRIMARY} onClick={() => void c.save()} disabled={!dirty || s.saving}>
            {s.saving ? <LoaderCircle size={15} className="animate-spin" /> : s.saved && !dirty ? <Check size={15} /> : null}
            {t('Save changes')}
          </button>
        </footer>
      </div>
    </div>
  )
}
