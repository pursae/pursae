import { useEffect, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { AnimatePresence, motion } from 'motion/react'
import { BookmarkPlus, Globe, Keyboard, RotateCcw, X } from 'lucide-react'
import { defaultPageLayout, findSection } from './data'
import { hostPartChoices, hostTemplate, hostThemeParts, siteLabel } from './host'
import { useB } from './store'
import type { PageLayout } from './types'
import { Segmented, Toggle, cn, ease } from './ui'
import { t } from './i18n'

export function Modal({ open, onClose, children, width = 520, top }: { open: boolean; onClose: () => void; children: ReactNode; width?: number; top?: boolean }) {
  return createPortal(
    <AnimatePresence>
      {open && (
        <motion.div
          className={cn('fixed inset-0 z-[80] flex justify-center bg-black/55 p-6 backdrop-blur-[2px]', top ? 'items-start pt-[12vh]' : 'items-center')}
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.18 }}
          onMouseDown={onClose}
        >
          <motion.div
            role="dialog"
            aria-modal="true"
            initial={{ opacity: 0, y: 12, scale: 0.98 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: 8, scale: 0.98 }}
            transition={{ duration: 0.24, ease }}
            onMouseDown={(e) => e.stopPropagation()}
            style={{ width }}
            className="max-h-[80vh] max-w-full overflow-hidden rounded-2xl border border-white/10 bg-ink-850 text-ink-100 shadow-[0_40px_120px_-20px_rgba(0,0,0,.8)]"
          >
            {children}
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>,
    document.body,
  )
}

function Head({ icon: I, title, sub, onClose }: { icon: typeof Globe; title: string; sub?: string; onClose: () => void }) {
  return (
    <div className="flex items-start gap-3 border-b border-white/[0.07] px-5 py-4">
      <span className="grid size-9 shrink-0 place-items-center rounded-lg bg-accent/15 text-accent-soft">
        <I size={17} />
      </span>
      <div className="min-w-0 flex-1">
        <h2 className="text-[15px] font-semibold">{title}</h2>
        {sub && <p className="mt-0.5 text-[12.5px] text-ink-400">{sub}</p>}
      </div>
      <button type="button" aria-label={t('Close')} onClick={onClose} className="grid size-8 place-items-center rounded-lg text-ink-400 hover:bg-white/[0.06] hover:text-white">
        <X size={16} />
      </button>
    </div>
  )
}

const field = 'w-full rounded-[10px] border border-white/[0.08] bg-ink-800 px-3 py-2.5 text-[14px] text-ink-100 outline-none transition placeholder:text-ink-500 focus:border-accent focus:ring-4 focus:ring-accent/20'

function slugify(t: string) {
  const map: Record<string, string> = { ç: 'c', ğ: 'g', ı: 'i', ö: 'o', ş: 's', ü: 'u' }
  return t
    .toLocaleLowerCase('tr')
    .replace(/[çğıöşü]/g, (c) => map[c])
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-|-$/g, '')
}

/** Template mode: a template has a name only; its address, SEO and layout come from the pages it shows on. */
function TemplateSettingsDialog() {
  const b = useB()
  const p = b.page
  const close = () => b.setDialog(null)
  return (
    <>
      <Head icon={Globe} title={t('Template settings')} sub={t('The name of the template in the Theme Builder.')} onClose={close} />
      <div className="px-5 py-5">
        <label className="block">
          <span className="mb-1.5 block text-[12.5px] font-medium text-ink-300">{t('Template name')}</span>
          <input value={p.title} onChange={(e) => b.setPage({ ...p, title: e.target.value })} className={field} />
        </label>
      </div>
      <div className="flex justify-end border-t border-white/[0.07] px-5 py-3">
        <button type="button" onClick={close} className="h-9 rounded-lg bg-accent px-4 text-[13px] font-semibold text-white hover:bg-[#6b89ff]">
          {t('OK')}
        </button>
      </div>
    </>
  )
}

/** PageSettings.layout while the theme draws the header and footer templates (contract §11.4). */
function LayoutField() {
  const b = useB()
  const value: PageLayout = b.page.layout ?? defaultPageLayout(b.doc)
  return (
    <div className="block">
      <span className="mb-1.5 block text-[12.5px] font-medium text-ink-300">{t('Header & footer')}</span>
      <Segmented<PageLayout>
        id="page-layout"
        value={value}
        onChange={(v) => b.setPage({ ...b.page, layout: v })}
        options={[
          { value: 'site', label: t('Site templates') },
          { value: 'canvas', label: t('This page only (canvas)') },
        ]}
      />
      <p className="mt-1.5 text-[12px] text-ink-500">
        {value === 'site' ? t('The header and footer templates of the site show around this page.') : t('The page shows only its own sections, without the header and footer of the site.')}
      </p>
      {value === 'site' && (
        <div className="mt-3 grid grid-cols-2 gap-3">
          <PartField type="header" label={t('Header')} />
          <PartField type="footer" label={t('Footer')} />
        </div>
      )}
    </div>
  )
}

/** PageSettings.header / footer: the site's (conditions), none, or one published template (patch 0047). */
function PartField({ type, label }: { type: 'header' | 'footer'; label: string }) {
  const b = useB()
  const choices = hostPartChoices(type)
  const cur = b.page[type] ?? ''
  const known = cur === '' || cur === 'none' || choices.some((c) => String(c.id) === cur)
  return (
    <label className="block">
      <span className="mb-1.5 block text-[12px] text-ink-400">{label}</span>
      <select
        value={cur}
        onChange={(e) => {
          const next = { ...b.page }
          if (e.target.value) next[type] = e.target.value
          else delete next[type]
          b.setPage(next)
        }}
        className={cn(field, 'py-2 text-[13px]')}
      >
        <option value="">{t('Site default')}</option>
        <option value="none">{t('None on this page')}</option>
        {choices.map((c) => (
          <option key={c.id} value={String(c.id)}>
            {c.type === 'layout' ? t('{v} · site layout', { v: c.title || t('(no title)') }) : c.title || t('(no title)')}
          </option>
        ))}
        {!known && <option value={cur}>{t('Unavailable template #{v}', { v: cur })}</option>}
      </select>
    </label>
  )
}

function PageSettingsDialog() {
  const b = useB()
  const p = b.page
  const set = (patch: Partial<typeof p>) => b.setPage({ ...p, ...patch })
  const close = () => b.setDialog(null)
  const site = siteLabel()
  const url = `${site}/${p.slug || ''}`
  if (hostTemplate()) return <TemplateSettingsDialog />
  return (
    <>
      <Head icon={Globe} title={t('Page settings')} sub={t('How should your page look on Google and when shared?')} onClose={close} />
      <div className="scroll-thin max-h-[60vh] space-y-4 overflow-y-auto px-5 py-5">
        <label className="block">
          <span className="mb-1.5 flex justify-between text-[12.5px] font-medium text-ink-300">
            {t('Page title')} <span className={cn(p.title.length > 60 ? 'text-amber-300' : 'text-ink-500')}>{p.title.length}/60</span>
          </span>
          <input value={p.title} onChange={(e) => set({ title: e.target.value })} className={field} />
        </label>
        <label className="block">
          <span className="mb-1.5 block text-[12.5px] font-medium text-ink-300">{t('Address')}</span>
          <div className="flex items-center rounded-[10px] border border-white/[0.08] bg-ink-800 pl-3 focus-within:border-accent">
            <span className="shrink-0 text-[14px] text-ink-500">{site}/</span>
            <input value={p.slug} placeholder={t('leave empty for the home page')} onChange={(e) => set({ slug: slugify(e.target.value) })} className="w-full bg-transparent px-1 py-2.5 text-[14px] outline-none placeholder:text-ink-500" />
          </div>
        </label>
        <label className="block">
          <span className="mb-1.5 flex justify-between text-[12.5px] font-medium text-ink-300">
            {t('Description')} <span className={cn(p.description.length > 160 ? 'text-amber-300' : 'text-ink-500')}>{p.description.length}/160</span>
          </span>
          <textarea rows={3} value={p.description} onChange={(e) => set({ description: e.target.value })} className={cn(field, 'resize-none')} />
        </label>
        <div className="flex items-center justify-between rounded-[10px] bg-white/[0.03] px-3 py-2.5 ring-1 ring-white/[0.06]">
          <div>
            <div className="text-[13px] font-medium">{t('Show in search engines')}</div>
            <div className="text-[12px] text-ink-500">{t('When off, Google does not list this page.')}</div>
          </div>
          <Toggle label={t('Show in search engines')} on={p.indexable} onChange={(v) => set({ indexable: v })} />
        </div>
        {hostThemeParts() && <LayoutField />}
        <div>
          <div className="mb-2 text-[11px] font-semibold uppercase tracking-[.1em] text-ink-500">{t('Google preview')}</div>
          <div className="rounded-xl bg-white p-4 font-[Arial,sans-serif]">
            <div className="text-[12px] text-[#4d5156]">{url}</div>
            <div className="mt-0.5 truncate text-[18px] leading-snug text-[#1a0dab]">{p.title || t('Untitled page')}</div>
            <div className="mt-1 line-clamp-2 text-[13px] leading-[1.5] text-[#4d5156]">{p.description || t('No description yet.')}</div>
          </div>
        </div>
      </div>
      <div className="flex justify-end border-t border-white/[0.07] px-5 py-3">
        <button type="button" onClick={close} className="h-9 rounded-lg bg-accent px-4 text-[13px] font-semibold text-white hover:bg-[#6b89ff]">
          {t('OK')}
        </button>
      </div>
    </>
  )
}

export const SHORTCUTS: [string, string][] = [
  ['⌘ K', t('Command palette: search everything')],
  ['⌘ Z  /  ⇧ ⌘ Z', t('Undo / Redo')],
  ['⌘ C  /  ⌘ V', t('Copy section / paste below')],
  ['⌘ D', t('Duplicate section')],
  ['⌘ A', t('Select all layers')],
  [t('⌘ + click'), t('Add a layer to the selection')],
  [t('⇧ + click'), t('Select the layers in between')],
  ['⌘ +  /  ⌘ −', t('Zoom in / out')],
  ['⌘ 0', t('Fit width')],
  ['⌥ ↑  /  ⌥ ↓', t('Move section up / down')],
  ['⌫', t('Delete the selected section')],
  [t('Double-click'), t('Edit text on the page')],
  [t('Right-click'), t('Element and section menu')],
  ['P', t('Toggle preview')],
  ['/', t('Search widgets (Studio)')],
  ['Esc', t('Clear selection / close')],
  [t('Shift + drag'), t('Adjust spacing in 1px steps')],
  ['?', t('Open this list')],
]

function ShortcutsDialog() {
  const b = useB()
  return (
    <>
      <Head icon={Keyboard} title={t('Keyboard shortcuts')} sub={t('On Windows, use Ctrl instead of ⌘.')} onClose={() => b.setDialog(null)} />
      <div className="grid gap-px p-3">
        {SHORTCUTS.map(([k, d]) => (
          <div key={k} className="flex items-center justify-between rounded-lg px-3 py-2 hover:bg-white/[0.03]">
            <span className="text-[13px] text-ink-200">{d}</span>
            <kbd className="rounded-md bg-white/[0.07] px-2 py-1 font-mono text-[11px] text-ink-300">{k}</kbd>
          </div>
        ))}
      </div>
    </>
  )
}

function SaveDialog({ sectionId }: { sectionId: string }) {
  const b = useB()
  const s = findSection(b.doc, sectionId)
  const [name, setName] = useState(s ? t('{name} · custom', { name: s.name }) : '')
  useEffect(() => setName(s ? t('{name} · custom', { name: s.name }) : ''), [s?.id]) // eslint-disable-line react-hooks/exhaustive-deps
  const close = () => b.setDialog(null)
  const save = () => {
    b.saveComponent(sectionId, name.trim())
    close()
  }
  return (
    <>
      <Head icon={BookmarkPlus} title={t('Save as component')} sub={t('You can add the saved section, with all its settings, anywhere again.')} onClose={close} />
      <div className="px-5 py-5">
        <input autoFocus value={name} onChange={(e) => setName(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && save()} className={field} placeholder={t('Component name')} />
      </div>
      <div className="flex justify-end gap-2 border-t border-white/[0.07] px-5 py-3">
        <button type="button" onClick={close} className="h-9 rounded-lg px-4 text-[13px] font-medium text-ink-300 hover:bg-white/[0.06]">
          {t('Cancel')}
        </button>
        <button type="button" onClick={save} className="h-9 rounded-lg bg-accent px-4 text-[13px] font-semibold text-white hover:bg-[#6b89ff]">
          {t('Save')}
        </button>
      </div>
    </>
  )
}

function ResetDialog() {
  const b = useB()
  const close = () => b.setDialog(null)
  const reset = () => {
    close()
    b.resetPage()
  }
  return (
    <>
      <Head icon={RotateCcw} title={t('Empty this page?')} sub={t('Every section on this page is removed and the page starts empty. Your site colours and fonts stay.')} onClose={close} />
      <div className="flex justify-end gap-2 px-5 py-3">
        <button type="button" autoFocus onClick={close} className="h-9 rounded-lg px-4 text-[13px] font-medium text-ink-300 hover:bg-white/[0.06]">
          {t('Cancel')}
        </button>
        <button type="button" onClick={reset} className="h-9 rounded-lg bg-red-500/90 px-4 text-[13px] font-semibold text-white hover:bg-red-500">
          {t('Empty the page')}
        </button>
      </div>
    </>
  )
}

export function Dialogs() {
  const b = useB()
  const d = b.dialog
  return (
    <Modal open={!!d} onClose={() => b.setDialog(null)} width={d === 'shortcuts' ? 460 : 520}>
      {d === 'settings' && <PageSettingsDialog />}
      {d === 'shortcuts' && <ShortcutsDialog />}
      {d === 'reset' && <ResetDialog />}
      {d && typeof d === 'object' && <SaveDialog sectionId={d.save} />}
    </Modal>
  )
}
