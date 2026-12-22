import type { ReactNode } from 'react'
import type { BgSettings, ContainerBox, ElKind, GridSettings, Item, Section, SectionKind, SectionStyle } from '../types'

/** Style filters of the design library. */
export const STYLE_TAGS = ['Minimal', 'Modern', 'Corporate', 'Dark', 'Daring', 'Editorial', 'Glass', 'Gradient', 'E-commerce', 'SaaS', 'Agency', 'Portfolio'] as const
export type StyleTag = (typeof STYLE_TAGS)[number]

/** Sector filters of the design library (patch 0041): the kinds of business a design suits. */
export const SECTORS = ['Restaurant', 'Café', 'Law', 'Health', 'Agency', 'Portfolio', 'E-commerce', 'Events', 'Education'] as const
export type Sector = (typeof SECTORS)[number]

/**
 * A content key only some designs use (stats, logos, extra images…). Stored in `section.content`
 * like the built-in fields; `def` fills it in when a design that needs it is applied.
 */
export interface ExtraField {
  key: string
  label: string
  el: ElKind
  def: string
  multiline?: boolean
  group?: string
  hint?: string
  /** No plain field in the panels: a panel of its own edits it (patch 0054). */
  hidden?: boolean
}

export interface Variant {
  /** Unique within the kind; stored in `section.content.variant` ('default' = the built-in design). */
  id: string
  name: string
  tags: StyleTag[]
  /** Businesses the design suits (sector filter of the library, AI catalogue). */
  sectors?: Sector[]
  /** One line for the library tooltip and the AI catalogue. */
  blurb: string
  /** Renderer; omitted for the built-in design. */
  C?: (p: { s: Section }) => ReactNode
  /** Extra content keys (of the kind's `fields`) this design shows. */
  extras?: string[]
  /** Built-in field / option keys this design doesn't show (hidden in the panels). */
  hide?: string[]
  /** Applied with the design and reset when another design is chosen. */
  style?: Partial<SectionStyle>
  box?: Partial<ContainerBox>
  bg?: Partial<BgSettings>
  grid?: Partial<GridSettings>
  /** Top up the item list from the kind's `pool` to at least this many items. */
  minItems?: number
  /** Each card has a photo (Item.image), picked in the panels (patch 0036). */
  itemImages?: boolean
  /**
   * Finished sample copy for a NEW section in this design (library thumbnails, "add"): content keys
   * over the kind's defaults and, when given, the item list. Never applied when an existing section
   * switches to the design (its texts are kept).
   */
  sample?: { content?: Record<string, string>; items?: Omit<Item, 'id'>[] }
}

export interface KindVariants {
  kind: SectionKind
  /** Extra content keys used by some designs of this kind. */
  fields: ExtraField[]
  /** Items appended when a design needs more than the section has (minItems). */
  pool?: Omit<Item, 'id'>[]
  variants: Variant[]
}
