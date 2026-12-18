import { useEffect, useRef, useState } from 'react'
import { AnimatePresence, motion } from 'motion/react'
import { Check, ChevronDown, Copy, Eye, EyeOff, Minus, Plus, Trash2, X, type LucideIcon } from 'lucide-react'
import { allHidden } from './picks'
import { useB } from './store'
import { SCREENS, screenOf, stepZoom } from './view'
import { Tip, cn, ease } from './ui'
import { t } from './i18n'

/* Floating bars of the canvas (patch 0051): screen size and zoom, and the actions of several selected layers. */

const BAR = 'absolute z-[45] flex items-center rounded-full border border-white/10 bg-[#1b1c20]/95 p-1 text-ink-200 shadow-xl shadow-black/30 backdrop-blur'
const BTN = 'grid size-7 place-items-center rounded-full text-ink-300 transition-colors hover:bg-white/10 hover:text-white'

function Choice({ label, hint, on, onClick }: { label: string; hint?: string; on: boolean; onClick: () => void }) {
  return (
    <button type="button" role="menuitemradio" aria-checked={on} onClick={onClick} className={cn('flex h-8 w-full items-center gap-2 rounded-md px-2 text-left text-[12px]', on ? 'text-white' : 'text-ink-300 hover:bg-white/[0.06] hover:text-white')}>
      <Check size={13} className={cn('shrink-0 text-accent-soft', !on && 'invisible')} />
      <span className="flex-1 whitespace-nowrap">{label}</span>
      {hint && <span className="whitespace-nowrap font-mono text-[10.5px] text-ink-500">{hint}</span>}
    </button>
  )
}

/** A button of the bar that opens a small list above it. */
function Menu({ label, name, children }: { label: string; name: string; children: (close: () => void) => React.ReactNode }) {
  const [open, setOpen] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const down = (e: PointerEvent) => !box.current?.contains(e.target as Node) && setOpen(false)
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.stopPropagation()
      setOpen(false)
    }
    window.addEventListener('pointerdown', down, true)
    window.addEventListener('keydown', key, true)
    return () => {
      window.removeEventListener('pointerdown', down, true)
      window.removeEventListener('keydown', key, true)
    }
  }, [open])
  return (
    <div ref={box} className="relative">
      <button type="button" aria-label={`${name}: ${label}`} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen((o) => !o)} className="flex h-7 items-center gap-1 rounded-full px-2.5 text-[12px] font-medium tabular-nums text-ink-200 hover:bg-white/10 hover:text-white">
        {label} <ChevronDown size={12} className={cn('transition-transform', open && 'rotate-180')} />
      </button>
      {open && (
        <div role="menu" aria-label={name} className="absolute bottom-[calc(100%+8px)] left-0 min-w-[210px] rounded-[10px] border border-white/10 bg-[#1b1c20] p-1 shadow-2xl shadow-black/50">
          {children(() => setOpen(false))}
        </div>
      )}
    </div>
  )
}

/** Bottom left: the screen the desktop design is drawn at, and the zoom. scale is what the canvas shows now; null where the canvas fits itself (a page of code sections). */
export function ZoomBar({ scale }: { scale: number | null }) {
  const b = useB()
  const { view, setView } = b
  const screen = screenOf(view)
  if (scale === null && b.device !== 'desktop') return null
  return (
    <div className={cn(BAR, 'bottom-4 left-5')} data-canvas-zoom>
      {b.device === 'desktop' && (
        <Menu name={t('Screen size')} label={screen ? `${screen.w} × ${screen.h}` : t('Auto')}>
          {(close) => (
            <>
              <Choice label={t('Auto')} hint={t('fills the panel')} on={!screen} onClick={() => (setView({ ...view, size: 'auto' }), close())} />
              {SCREENS.map((s) => (
                <Choice key={s.id} label={`${s.w} × ${s.h}`} on={screen?.id === s.id} onClick={() => (setView({ ...view, size: s.id }), close())} />
              ))}
            </>
          )}
        </Menu>
      )}
      {scale !== null && (
        <>
          {b.device === 'desktop' && <span className="mx-1 h-4 w-px bg-white/10" />}
          <Tip label={t('Zoom out')} side="top" kbd="⌘−">
            <button type="button" aria-label={t('Zoom out')} onClick={() => setView({ ...view, zoom: stepZoom(scale, -1) })} className={BTN}>
              <Minus size={14} />
            </button>
          </Tip>
          <Menu name={t('Zoom')} label={`${Math.round(scale * 100)}%`}>
            {(close) => (
              <>
                <Choice label={t('Fit width')} hint="⌘0" on={view.zoom === 'fit'} onClick={() => (setView({ ...view, zoom: 'fit' }), close())} />
                <Choice label={t('Fit whole page')} on={view.zoom === 'page'} onClick={() => (setView({ ...view, zoom: 'page' }), close())} />
                {[0.5, 0.75, 1, 1.5, 2].map((z) => (
                  <Choice key={z} label={`${z * 100}%`} on={view.zoom === z} onClick={() => (setView({ ...view, zoom: z }), close())} />
                ))}
              </>
            )}
          </Menu>
          <Tip label={t('Zoom in')} side="top" kbd="⌘+">
            <button type="button" aria-label={t('Zoom in')} onClick={() => setView({ ...view, zoom: stepZoom(scale, 1) })} className={BTN}>
              <Plus size={14} />
            </button>
          </Tip>
        </>
      )}
    </div>
  )
}

/** Top centre: what can be done with all selected layers at once. */
export function PickBar() {
  const b = useB()
  const n = b.picks.length
  const show = allHidden(b.doc, b.picks)
  const act = (Icon: LucideIcon, label: string, run: () => void, danger?: boolean) => (
    <button type="button" onClick={run} className={cn('flex h-7 items-center gap-1.5 rounded-full px-2.5 text-[12px] font-medium', danger ? 'hover:bg-red-500/20 hover:text-red-300' : 'hover:bg-white/10 hover:text-white')}>
      <Icon size={13} /> {label}
    </button>
  )
  return (
    <AnimatePresence>
      {n > 0 && !b.preview && (
        <motion.div role="toolbar" aria-label={t('Selected layers')} initial={{ opacity: 0, y: -8, x: '-50%' }} animate={{ opacity: 1, y: 0, x: '-50%' }} exit={{ opacity: 0, y: -8, x: '-50%' }} transition={{ duration: 0.2, ease }} className={cn(BAR, 'left-1/2 top-4 whitespace-nowrap')}>
          <span className="px-2.5 text-[12px] font-semibold text-white" aria-live="polite">
            {n === 1 ? t('1 layer selected') : t('{n} layers selected', { n })}
          </span>
          {act(show ? Eye : EyeOff, show ? t('Show') : t('Hide'), () => b.runOnPicks('hide'))}
          {act(Copy, t('Duplicate'), () => b.runOnPicks('duplicate'))}
          {act(Trash2, t('Delete'), () => b.runOnPicks('delete'), true)}
          <button type="button" aria-label={t('Clear selection')} onClick={() => b.select(null)} className={BTN}>
            <X size={14} />
          </button>
        </motion.div>
      )}
    </AnimatePresence>
  )
}
