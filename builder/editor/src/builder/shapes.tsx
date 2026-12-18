import type { CSSProperties } from 'react'
import type { BgSettings, ShapeId } from './types'
import { t } from './i18n'

/** Shape divider height bounds (px); the Go contract checks the same range. */
export const SHAPE_H_MIN = 20
export const SHAPE_H_MAX = 200
export const SHAPE_H_DEFAULT = 64

const zigzag = () => {
  let d = 'M0,100 L0,80'
  for (let i = 1; i <= 20; i++) d += ` L${i * 50},${i % 2 ? 20 : 80}`
  return `${d} L1000,100 Z`
}

const clouds = () => {
  let d = 'M0,100 L0,70'
  for (let i = 1; i <= 10; i++) d += ` A55,${i % 2 ? 50 : 40} 0 0 1 ${i * 100},${i % 2 ? 78 : 66}`
  return `${d} L1000,100 Z`
}

/**
 * Filled paths in a 1000×100 box; the fill hugs the bottom edge (y=100).
 * The top divider is the same drawing turned 180°.
 */
export const SHAPES: Record<Exclude<ShapeId, 'none'>, string> = {
  wave: 'M0,50 C150,100 350,0 500,50 C650,100 850,0 1000,50 L1000,100 L0,100 Z',
  curve: 'M0,100 Q500,0 1000,100 Z',
  slant: 'M0,100 L1000,0 L1000,100 Z',
  triangle: 'M0,100 L500,0 L1000,100 Z',
  zigzag: zigzag(),
  clouds: clouds(),
}

export const SHAPE_CHOICES: { id: ShapeId; name: string }[] = [
  { id: 'none', name: t('None') },
  { id: 'wave', name: t('Wave') },
  { id: 'curve', name: t('Curve') },
  { id: 'slant', name: t('Slant') },
  { id: 'triangle', name: t('Triangle') },
  { id: 'zigzag', name: t('Zigzag') },
  { id: 'clouds', name: t('Clouds') },
]

export const isShape = (v: unknown): v is Exclude<ShapeId, 'none'> => typeof v === 'string' && Object.prototype.hasOwnProperty.call(SHAPES, v)

export const shapeHeight = (h: unknown) => (typeof h === 'number' && Number.isFinite(h) ? Math.min(SHAPE_H_MAX, Math.max(SHAPE_H_MIN, Math.round(h))) : SHAPE_H_DEFAULT)

/** The drawing alone (also the picker preview). */
export function ShapePath({ id, className, style }: { id: Exclude<ShapeId, 'none'>; className?: string; style?: CSSProperties }) {
  return (
    <svg viewBox="0 0 1000 100" preserveAspectRatio="none" className={className} style={style} aria-hidden="true" focusable="false">
      <path d={SHAPES[id]} fill="currentColor" />
    </svg>
  )
}

/**
 * Shape dividers at a section's top / bottom edge. A layer of its own (not inside [data-mbg]),
 * so background parallax never pulls the edge away from the section border.
 */
export function ShapeDividers({ bg }: { bg?: Partial<BgSettings> }) {
  const top = isShape(bg?.shapeTop) ? bg.shapeTop : undefined
  const bottom = isShape(bg?.shapeBottom) ? bg.shapeBottom : undefined
  if (!top && !bottom) return null
  const h = shapeHeight(bg?.shapeHeight)
  const color = bg?.shapeColor || '#ffffff'
  const flip = bg?.shapeFlip ? ' scaleX(-1)' : ''
  const edge = (pos: 'top' | 'bottom', id: Exclude<ShapeId, 'none'>) => (
    <ShapePath
      id={id}
      className="absolute left-0 block w-full"
      style={{ [pos]: -1, height: h, color, transform: (pos === 'top' ? 'rotate(180deg)' : '') + flip || undefined }}
    />
  )
  return (
    <div className="pointer-events-none absolute inset-0 overflow-hidden" aria-hidden="true">
      {top && edge('top', top)}
      {bottom && edge('bottom', bottom)}
    </div>
  )
}
