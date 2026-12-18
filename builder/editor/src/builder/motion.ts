import { useLayoutEffect, useRef, type RefObject } from 'react'
import type { EasingId, ElStyle, EntranceId, HoverId, MotionSettings, Section, SectionStyle } from './types'
import { EASING_CSS, MOTION_DEFAULTS, arm, hasEntrance, hasScrollFx, playOnView, reducedMotion, scrollFx, sectionTargets, type Motion } from './motion-core'
import './motion.css'
import { t } from './i18n'

export { MOTION_DEFAULTS, hasEntrance, hasScrollFx, reducedMotion, type Motion }

/* ---------- Presets ---------- */
export const ENTRANCES: { id: EntranceId; label: string; heavy?: boolean }[] = [
  { id: 'none', label: t('None') },
  { id: 'fade', label: t('Fade in') },
  { id: 'fade-up', label: t('Fade in from below') },
  { id: 'fade-down', label: t('Fade in from above') },
  { id: 'fade-left', label: t('Fade in from the left') },
  { id: 'fade-right', label: t('Fade in from the right') },
  { id: 'zoom-in', label: t('Zoom in') },
  { id: 'zoom-out', label: t('Zoom out') },
  { id: 'slide-up', label: t('Slide up'), heavy: true },
  { id: 'slide-left', label: t('Slide in from the left'), heavy: true },
  { id: 'slide-right', label: t('Slide in from the right'), heavy: true },
  { id: 'blur', label: t('Blur to focus') },
  { id: 'flip', label: t('Flip'), heavy: true },
  { id: 'bounce', label: t('Bounce'), heavy: true },
]

export const EASINGS: { id: EasingId; label: string; css: string }[] = [
  { id: 'smooth', label: t('Soft'), css: EASING_CSS.smooth },
  { id: 'ease-out', label: t('Ease out'), css: EASING_CSS['ease-out'] },
  { id: 'ease-in-out', label: t('Ease in · ease out'), css: EASING_CSS['ease-in-out'] },
  { id: 'ease', label: t('Standard'), css: EASING_CSS.ease },
  { id: 'spring', label: t('Elastic (overshoot)'), css: EASING_CSS.spring },
  { id: 'linear', label: t('Linear'), css: EASING_CSS.linear },
]

export const HOVERS: { id: HoverId; label: string }[] = [
  { id: 'none', label: t('None') },
  { id: 'lift', label: t('Lift up') },
  { id: 'glow', label: t('Glow') },
  { id: 'scale', label: t('Scale up') },
]

/** Old `style.anim` values. */
const LEGACY: Record<string, EntranceId> = { fade: 'fade', up: 'fade-up', zoom: 'zoom-in', left: 'fade-left' }
export const legacyEntrance = (anim?: string): EntranceId | undefined => (anim ? LEGACY[anim] : undefined)

export function getMotion(s: Section): Motion {
  const m = s.style.motion
  return { ...MOTION_DEFAULTS, ...m, entrance: m?.entrance ?? legacyEntrance(s.style.anim) ?? 'none' }
}

export const getElMotion = (es?: ElStyle): Motion => ({ ...MOTION_DEFAULTS, ...es?.motion })

/** Style patch for the section; folds the legacy `anim` field into `motion`. */
export function motionPatch(s: Section, patch: MotionSettings): Partial<SectionStyle> {
  const legacy = legacyEntrance(s.style.anim)
  return { motion: { ...(legacy ? { entrance: legacy } : {}), ...s.style.motion, ...patch }, anim: undefined }
}

export const isHeavy = (m: MotionSettings) => !!ENTRANCES.find((e) => e.id === m.entrance)?.heavy || !!m.parallax || !!m.sticky
export const entranceLabel = (id: EntranceId) => ENTRANCES.find((e) => e.id === id)?.label ?? id

/** Non-default motion fields (AI page context); undefined when the section has no motion. */
export function motionSummary(s: Section): Partial<Motion> | undefined {
  const m = getMotion(s)
  const out = Object.fromEntries(Object.entries(m).filter(([k, v]) => v !== MOTION_DEFAULTS[k as keyof Motion])) as Partial<Motion>
  if (m.entrance === 'none') for (const k of ['duration', 'delay', 'easing', 'repeat', 'stagger', 'staggerDelay'] as const) delete out[k]
  if (!m.parallax) delete out.parallaxTarget
  if (m.hover === 'none') delete out.hoverTarget
  return Object.keys(out).length ? out : undefined
}

/** Section attributes for the CSS-only effects (sticky, hover); preview / live output only. */
export function motionAttrs(s: Section, live: boolean): { 'data-msticky'?: string; 'data-mhover'?: HoverId; 'data-mhover-on'?: 'self' | 'items' } {
  if (!live) return {}
  const m = getMotion(s)
  return {
    ...(m.sticky ? { 'data-msticky': '' } : {}),
    ...(m.hover !== 'none' ? { 'data-mhover': m.hover, 'data-mhover-on': m.hoverTarget } : {}),
  }
}

/* ---------- Targets ---------- */
function tracks(root: HTMLElement, sectionId: string, m: Motion, els: [string, Motion][]) {
  const own = els.map(([key, em]) => ({ el: root.querySelector<HTMLElement>(`[data-el="${sectionId}:${CSS.escape(key)}"]`), m: em })).filter((t): t is { el: HTMLElement; m: Motion } => !!t.el)
  return {
    section: sectionTargets(root, m, '[data-grid]', new Set(own.map((t) => t.el))),
    own: own.map((t) => ({ ...t, offset: 0 })),
  }
}

/* ---------- Replay ("Önizle" in the inspector) ---------- */
const REPLAY = 'builder:motion-replay'

export function replayMotion(sectionId: string, el?: string) {
  const node = document.querySelector<HTMLElement>(`[data-section="${sectionId}"]`)
  const fire = () => window.dispatchEvent(new CustomEvent(REPLAY, { detail: { id: sectionId, el } }))
  if (!node) return fire()
  const r = node.getBoundingClientRect()
  const inView = r.top < window.innerHeight * 0.8 && r.bottom > 80
  if (inView) return fire()
  node.scrollIntoView({ block: 'start', behavior: 'smooth' })
  window.setTimeout(fire, 450)
}

/* ---------- Hook used by the canvas frame ---------- */
/**
 * Entrance animations and scroll effects for one section. `live` (preview / published page) plays them on
 * scroll; while editing nothing is hidden and only the inspector's "Önizle" replays the entrance.
 * Content stays visible if this never runs (progressive enhancement).
 */
export function useSectionMotion(ref: RefObject<HTMLElement | null>, s: Section, live: boolean) {
  const m = getMotion(s)
  const els = Object.entries(s.els ?? {})
    .filter(([, es]) => es.motion && hasEntrance(es.motion))
    .map(([k, es]) => [k, getElMotion(es)] as [string, Motion])
  const sig = JSON.stringify([m, els])
  const cfg = useRef({ m, els })
  cfg.current = { m, els }

  useLayoutEffect(() => {
    const root = ref.current
    const section = root?.closest<HTMLElement>('[data-section]')
    if (!root || !section) return
    const { m, els } = cfg.current
    const reduced = reducedMotion()
    const cleanups: (() => void)[] = []
    let replaying: Animation[] = []

    if (live) {
      const { section: list, own } = tracks(root, s.id, m, els)
      const groups = [...(list.length ? [{ trigger: root, items: list, repeat: m.repeat }] : []), ...own.map((t) => ({ trigger: t.el, items: [t], repeat: t.m.repeat }))]
      for (const g of groups) cleanups.push(playOnView(g.trigger, g.items, g.repeat, reduced))
      if (!reduced && hasScrollFx(m)) cleanups.push(scrollFx(section, root, m, '[data-mbg]'))
    }

    const onReplay = (e: Event) => {
      const d = (e as CustomEvent<{ id: string; el?: string }>).detail
      if (d?.id !== s.id) return
      replaying.forEach((a) => a.cancel())
      const { m, els } = cfg.current
      const t = tracks(root, s.id, d.el ? MOTION_DEFAULTS : m, d.el ? els.filter(([k]) => k === d.el) : els)
      replaying = [...t.section, ...t.own].map((x) => arm(x, reduced)).filter((a): a is Animation => !!a)
      replaying.forEach((a) => a.play())
    }
    window.addEventListener(REPLAY, onReplay)

    return () => {
      window.removeEventListener(REPLAY, onReplay)
      replaying.forEach((a) => a.cancel())
      cleanups.forEach((f) => f())
    }
  }, [ref, s.id, sig, live])
}

/* ---------- Motion attributes of the published page (contract §5 "motion") ---------- */
type MotionAttrs = Record<string, string>

/** data-wb-* attributes of an entrance / scroll effect; `scope` marks a section's content (animates its children). */
export function motionData(m: Motion, scope: boolean): MotionAttrs {
  const a: MotionAttrs = {}
  if (hasEntrance(m)) {
    a['data-wb-motion'] = m.entrance
    if (scope) a['data-wb-scope'] = ''
    if (m.duration !== MOTION_DEFAULTS.duration) a['data-wb-dur'] = String(Math.round(m.duration))
    if (m.delay !== MOTION_DEFAULTS.delay) a['data-wb-delay'] = String(Math.round(m.delay))
    if (m.easing !== MOTION_DEFAULTS.easing) a['data-wb-ease'] = m.easing
    if (m.repeat) a['data-wb-repeat'] = ''
    if (scope && m.stagger) a['data-wb-stagger'] = String(Math.round(m.staggerDelay))
  }
  if (scope && hasScrollFx(m)) {
    if (m.parallax) {
      a['data-wb-parallax'] = String(Math.round(m.parallax))
      a['data-wb-parallax-on'] = m.parallaxTarget
    }
    if (m.scrollFade) a['data-wb-scroll-fade'] = ''
    if (m.scrollScale) a['data-wb-scroll-scale'] = ''
  }
  return a
}
