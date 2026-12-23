/**
 * The Style tab of an element per device (deviceStyle.ts): the values the shown device has, changes
 * written to that device, and a mark with a way back on every setting that has a value of its own there.
 */
import { Smartphone, Tablet } from 'lucide-react'
import { fieldKind, isCardEl } from './data'
import { clearOwn, esAt, ownKeys } from './deviceStyle'
import { t } from './i18n'
import type { Device as LDevice } from './localStyles'
import { useB } from './store'
import type { Device, ElStyle, Section } from './types'

export const toLocal = (d: Device): LDevice => (d === 'desktop' ? '' : d)
const deviceName = (bp: LDevice) => (bp === 'mobile' ? t('Mobile') : t('Tablet'))

/** What a control's label shows for the device: nothing, or that the value is this device's own. */
export type OwnMark = { bp: LDevice; clear: () => void } | undefined

export function useDeviceEl(s: Section, el: string) {
  const b = useB()
  const bp = toLocal(b.device)
  const kind = isCardEl(el) ? 'card' : fieldKind(s, el)
  const es: ElStyle = esAt(s, el, bp, kind)
  const own = ownKeys(s.local, el, bp, kind)
  const set = (patch: Partial<ElStyle>, key?: string) => b.dispatch({ type: 'elStyle', id: s.id, el, patch, key, bp })
  /** Back to the settings of the section's design (desktop), or to the wider device's. */
  const reset = () => b.dispatch({ type: 'elStyle', id: s.id, el, patch: null, bp })
  const mark = (...keys: (keyof ElStyle)[]): OwnMark =>
    keys.some((k) => own.has(k)) ? { bp, clear: () => b.dispatch({ type: 'local', id: s.id, el, bp, st: '', decls: clearOwn(s.local, el, bp, kind, keys) }) } : undefined
  /** Whether the control's own "back to default" has something to take away here. */
  const has = (k: keyof ElStyle) => (bp ? own.has(k) : es[k] !== undefined && es[k] !== '')
  return { b, bp, es, own, set, reset, mark, has }
}

/** The small device icon beside a label whose value is this device's own; a click goes back to the wider device's. */
export function OwnBadge({ own }: { own: OwnMark }) {
  if (!own) return null
  const I = own.bp === 'mobile' ? Smartphone : Tablet
  const label = t('Only on {device} · click to use the value of the wider screens', { device: deviceName(own.bp) })
  return (
    <button type="button" title={label} aria-label={label} onClick={own.clear} className="ml-1 inline-grid size-4 place-items-center rounded bg-accent/20 align-[-3px] text-accent-soft hover:bg-accent/40 hover:text-white">
      <I size={10} />
    </button>
  )
}

/** The first line of a style tab in the tablet and phone view: where a change made here applies. */
export function DeviceNote({ shared }: { shared?: 'element' | 'section' }) {
  const bp = toLocal(useB().device)
  if (!bp) return null
  const I = bp === 'mobile' ? Smartphone : Tablet
  return (
    <p className="flex items-start gap-2 border-b border-white/[0.07] bg-accent/[0.08] px-4 py-2.5 text-[11.5px] leading-relaxed text-ink-200">
      <I size={13} className="mt-[3px] shrink-0 text-accent-soft" />
      <span>
        {shared === 'section'
          ? t('These settings are the same on every screen size.')
          : shared
            ? t('These settings are the same on every screen size. Values for one device: Advanced › Device and state styles.')
            : bp === 'mobile'
            ? t('Size, color and spacing changed here apply to phones only. The font family, the icon and the section’s settings are the same on every screen size.')
            : t('Size, color and spacing changed here apply to tablets and phones. The font family, the icon and the section’s settings are the same on every screen size.')}
      </span>
    </p>
  )
}
