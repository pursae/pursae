import { useEffect, useRef, useState } from 'react'
import { AnimatePresence, motion } from 'motion/react'
import { ArrowLeft, Check, ChevronDown, CloudCheck, Command, Sparkles, Contrast, Eye, EyeOff, Keyboard, Layers, LoaderCircle, Monitor, Plus, Redo2, Search, Smartphone, Tablet, Undo2 } from 'lucide-react'
import { HistoryButton } from './HistoryPanel'
import { useB } from './store'
import { useAi } from './ai/AiProvider'
import { fmtTokens } from './ai/providers'
import { getHost, hostAi, hostTemplate } from './host'
import type { Device, Mode } from './types'
import { IconBtn, Tip, cn, ease, spring } from './ui'
import { t } from './i18n'
import { doneLabel } from './pageStatus'
import { PageSwitcher } from './PageSwitcher'

const DEVICES: { d: Device; icon: typeof Monitor; label: string }[] = [
  { d: 'desktop', icon: Monitor, label: t('Desktop') },
  { d: 'tablet', icon: Tablet, label: 'Tablet' },
  { d: 'mobile', icon: Smartphone, label: t('Mobile') },
]

function ModeSwitch() {
  const b = useB()
  const opts: { m: Mode; label: string; tip: string }[] = [
    { m: 'basic', label: t('Simple'), tip: t('Only texts, photos and colors') },
    { m: 'studio', label: 'Studio', tip: t('Every tool and detailed style settings') },
    ...(hostAi().enabled ? [{ m: 'ai' as const, label: 'AI', tip: t('Edit by chatting') }] : []),
  ]
  return (
    <div className="flex h-8 rounded-[9px] bg-black/40 p-[3px] ring-1 ring-white/[0.07]" role="radiogroup" aria-label={t('Editing mode')}>
      {opts.map((o) => {
        const on = b.mode === o.m
        return (
          <Tip key={o.m} label={o.tip}>
            <button
              type="button"
              role="radio"
              aria-checked={on}
              onClick={() => b.setMode(o.m)}
              className={cn(
                'relative flex h-[26px] items-center gap-1 rounded-[7px] px-3.5 text-[12.5px] font-semibold transition-colors duration-200',
                on ? (o.m === 'ai' ? 'text-white' : 'text-[#2f4bd8]') : 'text-ink-400 hover:text-ink-200',
              )}
            >
              {on && (
                <motion.span
                  layoutId="mode-pill"
                  transition={spring}
                  className={cn('absolute inset-0 rounded-[7px] shadow-[0_1px_3px_rgba(0,0,0,.35)]', o.m === 'ai' ? 'bg-gradient-to-r from-[#8b5cf6] to-[#4f6af7]' : 'bg-white')}
                />
              )}
              {o.m === 'ai' && <Sparkles size={12} className={cn('relative', !on && 'text-[#a78bfa]')} />}
              <span className="relative">{o.label}</span>
            </button>
          </Tip>
        )
      })}
    </div>
  )
}

const collapse = {
  initial: { width: 0, opacity: 0 },
  animate: { width: 'auto', opacity: 1 },
  exit: { width: 0, opacity: 0 },
  transition: { duration: 0.32, ease },
}

function AiChip() {
  const ai = useAi()
  return (
    <button
      type="button"
      onClick={() => ai.setSettingsOpen('providers')}
      className="flex h-8 items-center gap-2 whitespace-nowrap rounded-lg bg-[#8b5cf6]/12 px-2.5 text-[12px] font-medium text-[#ddd6fe] ring-1 ring-[#8b5cf6]/30 transition hover:bg-[#8b5cf6]/20"
    >
      <Sparkles size={13} />
      {ai.engineLabel}
      <span className="h-3.5 w-px bg-white/15" />
      <span className="text-[#c4b5fd]/80">{fmtTokens(ai.totals.input + ai.totals.output)} token</span>
    </button>
  )
}

const LOGO_CLS = 'mr-2 flex h-8 items-center gap-1.5 rounded-lg px-2 text-[13.5px] font-semibold text-ink-100'

/** The product name opens a small menu; its first entry leaves the builder for the CMS dashboard. */
function Logo() {
  const exit = getHost().exitUrl
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const away = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false)
    }
    const esc = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    document.addEventListener('mousedown', away)
    document.addEventListener('keydown', esc)
    return () => {
      document.removeEventListener('mousedown', away)
      document.removeEventListener('keydown', esc)
    }
  }, [open])
  const name = <span className="hidden whitespace-nowrap xl:block">Pursae Web Builder</span>
  if (!exit) return <div className={LOGO_CLS}>{name}</div>
  return (
    <div ref={ref} className="relative mr-1">
      <button
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={t('Builder menu')}
        onClick={() => setOpen((v) => !v)}
        className={cn(LOGO_CLS, 'mr-0 outline-none transition hover:bg-white/[0.06] focus-visible:ring-2 focus-visible:ring-accent', open && 'bg-white/[0.06]')}
      >
        {name}
        <ChevronDown size={14} className={cn('text-ink-300 transition-transform', open && 'rotate-180')} />
      </button>
      {open && (
        <div role="menu" className="absolute left-0 top-full z-[60] mt-1.5 min-w-[220px] rounded-lg border border-white/10 bg-[#202227] p-1 shadow-xl shadow-black/40">
          <a
            role="menuitem"
            href={exit}
            autoFocus
            className="flex items-center gap-2 rounded-md px-2.5 py-2 text-[12.5px] font-medium text-ink-100 outline-none hover:bg-white/[0.07] focus-visible:bg-white/[0.07]"
          >
            <ArrowLeft size={14} className="text-ink-300" />
            {t('Back to the dashboard')}
          </a>
          {getHost().menuExtra?.(() => setOpen(false))}
        </div>
      )}
    </div>
  )
}

export function TopBar() {
  const b = useB()
  const studio = b.mode === 'studio'
  const aiOn = hostAi().enabled
  const template = !!hostTemplate()
  const extra = getHost().topBarExtra?.()
  return (
    <header className="relative z-50 flex h-[52px] shrink-0 items-center border-b border-white/[0.07] bg-ink-900">
      {/* left */}
      <div className="flex min-w-0 flex-1 items-center gap-1 pl-3 max-md:flex-none max-md:gap-0 max-md:pl-1">
        <Logo />
        <AnimatePresence initial={false}>
          {studio && (
            <motion.div key="studio-tools" {...collapse} className="flex items-center gap-0.5 overflow-hidden max-md:hidden">
              <IconBtn icon={Plus} label={t('Add element')} active={!b.selection && b.studioTab === 'widgets'} onClick={b.openWidgets} className="bg-white/[0.06]" />
              <IconBtn icon={Contrast} label={t('Globals')} onClick={() => { b.select(null); b.setStudioTab('globals') }} />
              <IconBtn icon={Keyboard} label={t('Keyboard shortcuts')} kbd="?" onClick={() => b.setDialog('shortcuts')} />
              <IconBtn icon={Search} label={t('Search widgets')} kbd="/" onClick={() => { b.openWidgets(); window.setTimeout(() => document.getElementById('widget-search')?.focus(), 320) }} />
              <span className="mx-1.5 h-5 w-px bg-white/10" />
            </motion.div>
          )}
        </AnimatePresence>
        <AnimatePresence initial={false}>
          {aiOn && b.mode === 'ai' && (
            <motion.div key="ai-tools" {...collapse} className="flex items-center overflow-hidden pr-2">
              <AiChip />
            </motion.div>
          )}
        </AnimatePresence>
        <IconBtn icon={Undo2} label={t('Undo')} kbd="⌘Z" disabled={!b.canUndo} onClick={() => b.dispatch({ type: 'undo' })} />
        {/* No room on the narrowest phones; the history has it too. */}
        <span className="max-[379px]:hidden">
          <IconBtn icon={Redo2} label={t('Redo')} kbd="⇧⌘Z" disabled={!b.canRedo} onClick={() => b.dispatch({ type: 'redo' })} />
        </span>
        <HistoryButton />
      </div>

      {/* center */}
      <div className="flex h-full items-center border-x border-white/[0.07] max-md:border-x-0">
        <PageSwitcher template={template} />
        {/* On a phone the bar at the bottom has the page's width. */}
        <div className="flex h-full items-center gap-1 px-3 max-md:hidden">
          {DEVICES.map(({ d, icon: I, label }) => (
            <Tip key={d} label={label}>
              <button type="button" aria-label={label} aria-pressed={b.device === d} onClick={() => b.setDevice(d)} className={cn('relative grid h-[52px] w-10 place-items-center transition-colors', b.device === d ? 'text-accent-soft' : 'text-ink-400 hover:text-ink-100')}>
                <I size={17} strokeWidth={1.75} />
                {b.device === d && <motion.span layoutId="device-line" transition={spring} className="absolute inset-x-1.5 bottom-0 h-[2px] rounded-full bg-accent-soft" />}
              </button>
            </Tip>
          ))}
        </div>
      </div>

      {/* right */}
      <div className="flex flex-1 items-center justify-end gap-1 pr-3 max-md:gap-0 max-md:pr-2">
        {extra != null && extra !== false && (
          <div data-wb-topbar-extra="" className="mr-1 flex min-w-0 items-center gap-1 max-md:hidden">
            {extra}
          </div>
        )}
        <Tip label={t('Search everything')} kbd="⌘K">
          <button type="button" onClick={() => b.setPaletteOpen(true)} className="mr-1 hidden h-8 items-center gap-2 rounded-lg bg-white/[0.04] pl-2.5 pr-2 text-[12px] text-ink-400 ring-1 ring-white/[0.06] transition-colors hover:text-ink-100 xl:flex">
            <Search size={13} /> {t('Search')}
            <span className="flex items-center gap-0.5 rounded bg-white/[0.07] px-1 py-px font-mono text-[10px]">
              <Command size={9} />K
            </span>
          </button>
        </Tip>
        <span className="xl:hidden">
          <IconBtn icon={Search} label={t('Search everything')} kbd="⌘K" onClick={() => b.setPaletteOpen(true)} />
        </span>
        {/* On a phone the command search switches the mode; it has everything this bar leaves out there. */}
        <span className="max-md:hidden">
          <ModeSwitch />
        </span>
        <AnimatePresence initial={false}>
          {studio && (
            <motion.div key="studio-right" {...collapse} className="flex items-center overflow-hidden pl-1 max-md:hidden">
              <IconBtn icon={Layers} label={t('Structure panel')} active={b.structureOpen} onClick={() => b.setStructureOpen(!b.structureOpen)} />
            </motion.div>
          )}
        </AnimatePresence>
        <IconBtn icon={b.preview ? EyeOff : Eye} label={b.preview ? t('Back to editing') : t('Preview')} kbd="P" active={b.preview} onClick={() => b.setPreview(!b.preview)} />
        <span className="mx-1.5 h-6 w-px bg-white/10 max-md:hidden" />
        <button
          type="button"
          onClick={b.publish}
          disabled={!b.dirty || b.publishState === 'busy'}
          className={cn(
            'relative flex h-8 min-w-[104px] items-center justify-center gap-1.5 overflow-hidden rounded-lg px-4 max-md:ml-1.5 max-md:min-w-[84px] max-md:px-2.5 text-[12.5px] font-semibold transition-colors duration-300',
            b.dirty || b.publishState === 'busy' ? 'bg-accent text-white hover:bg-[#6b89ff]' : 'bg-white/[0.06] text-ink-400',
          )}
        >
          <AnimatePresence mode="wait" initial={false}>
            <motion.span
              key={b.publishState === 'busy' ? 'busy' : b.dirty ? 'dirty' : 'done'}
              initial={{ y: 10, opacity: 0 }}
              animate={{ y: 0, opacity: 1 }}
              exit={{ y: -10, opacity: 0 }}
              transition={{ duration: 0.18 }}
              className="flex items-center gap-1.5"
            >
              {b.publishState === 'busy' ? (
                <>
                  <LoaderCircle size={14} className="animate-spin" /> {t('Publishing')}
                </>
              ) : b.dirty ? (
                t('Publish')
              ) : (
                <>
                  <Check size={14} strokeWidth={2.5} /> {doneLabel(b.pageStatus)}
                </>
              )}
            </motion.span>
          </AnimatePresence>
        </button>
      </div>
    </header>
  )
}
