import { createContext, useContext } from 'react'
import type { Device } from './types'

/**
 * The canvas as an artboard (patch 0051): the page is laid out at a real screen width and shown at a
 * scale. The scale is a CSS transform, never CSS zoom, so line breaks, container breakpoints and
 * sizes are those of that screen at every zoom.
 */
export interface CanvasView {
  /** Desktop screen size id (SCREENS), or 'auto': the panel's own width, never under AUTO_MIN. */
  size: string
  /** 'fit': the whole width is visible; 'page': the whole page is; a number: that scale. */
  zoom: 'fit' | 'page' | number
}

export const DEFAULT_VIEW: CanvasView = { size: 'auto', zoom: 'fit' }
/** Narrower than this is not a desktop: a small panel shows the page scaled down instead. */
export const AUTO_MIN = 1280

export const SCREENS: { id: string; w: number; h: number }[] = [
  { id: '1280', w: 1280, h: 720 },
  { id: '1366', w: 1366, h: 768 },
  { id: '1440', w: 1440, h: 900 },
  { id: '1920', w: 1920, h: 1080 },
  { id: '2560', w: 2560, h: 1440 },
]
export const DEVICE_W: Record<Exclude<Device, 'desktop'>, number> = { tablet: 820, mobile: 400 }

export const ZOOM_MIN = 0.1
export const ZOOM_MAX = 4
const STEPS = [0.1, 0.25, 0.33, 0.5, 0.67, 0.75, 0.9, 1, 1.25, 1.5, 2, 3, 4]

export const clampZoom = (z: number) => Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, z))

/** The next zoom step above (1) or below (-1) z. */
export function stepZoom(z: number, dir: 1 | -1): number {
  const next = dir > 0 ? STEPS.find((s) => s > z + 0.005) : [...STEPS].reverse().find((s) => s < z - 0.005)
  return next ?? (dir > 0 ? ZOOM_MAX : ZOOM_MIN)
}

export const screenOf = (view: CanvasView) => SCREENS.find((s) => s.id === view.size)

export interface Artboard {
  /** Layout width of the page in px. */
  width: number
  /** The chosen screen's height (its first screen), when one is chosen. */
  height?: number
  scale: number
  /** The page stands on the canvas with room around it, instead of filling the panel. */
  framed: boolean
}

/** Room around a framed page. */
export const STAGE_PAD = 24

/** Page width and scale for a panel of avail px; pageH is the page's unscaled height (zoom 'page'). */
export function artboard(device: Device, view: CanvasView, avail: { w: number; h: number }, pageH = 0): Artboard {
  const screen = device === 'desktop' ? screenOf(view) : undefined
  const width = device !== 'desktop' ? DEVICE_W[device] : screen ? screen.w : Math.max(AUTO_MIN, avail.w)
  const pad = device === 'desktop' ? 0 : STAGE_PAD
  let scale = typeof view.zoom === 'number' ? clampZoom(view.zoom) : Math.min(1, (avail.w - pad * 2) / width)
  if (view.zoom === 'page' && pageH > 0) scale = Math.min(scale, (avail.h - STAGE_PAD * 4) / pageH)
  scale = Math.max(ZOOM_MIN, scale)
  return { width, height: screen?.h, scale, framed: device !== 'desktop' || width * scale < avail.w - 1 }
}

/** A stored view, with anything unknown replaced by the default. */
export function readView(v: unknown): CanvasView {
  const o = (v && typeof v === 'object' ? v : {}) as Partial<CanvasView>
  return {
    size: SCREENS.some((s) => s.id === o.size) ? o.size! : 'auto',
    zoom: o.zoom === 'page' ? 'page' : typeof o.zoom === 'number' && Number.isFinite(o.zoom) ? clampZoom(o.zoom) : 'fit',
  }
}

/** The canvas scale, for pointer drags that change page px. */
export const ScaleCtx = createContext(1)
export const useScale = () => useContext(ScaleCtx)
