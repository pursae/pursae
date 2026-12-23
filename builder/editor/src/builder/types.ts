import type { LocalStyles } from './localStyles'
import type { FormFieldType } from './variants/form-fields'
import type { LucideIcon } from 'lucide-react'

export type Mode = 'basic' | 'studio' | 'ai'
export type Device = 'desktop' | 'tablet' | 'mobile'
export type SectionKind =
  | 'nav'
  | 'hero'
  | 'banner'
  | 'features'
  | 'media'
  | 'steps'
  | 'quote'
  | 'faq'
  | 'cta'
  | 'footer'
  | 'text'
  | 'image'
  | 'form'
  | 'layout'
  | 'html'
  | 'custom'
  /** Theme Builder: a grid of post cards (dynamic/loop.tsx, contract §11.4). */
  | 'loop'
  /** The design's own markup, published inline (Pursae code sections, CodeSection.tsx). */
  | 'code'
  | 'slot'
export type PaletteId = 'brand' | 'dark' | 'light' | 'soft' | 'sand'
export type FontPairId = 'elegant' | 'modern' | 'plain'
export type CornerId = 'sharp' | 'soft' | 'round'
export type ElKind = 'heading' | 'text' | 'button' | 'badge' | 'image' | 'link' | 'code' | 'box' | 'icon'

export interface Box4 {
  t: number
  r: number
  b: number
  l: number
}

/** Per-cell (child container) settings. */
export interface CellBox {
  width?: number // % of the row
  padding?: Box4
  bg?: string
  radius?: number
  valign?: 'start' | 'center' | 'end'
  halign?: 'start' | 'center' | 'end'
}

/** Per-element fine tuning (any heading, text, button, image…). */
export interface ElStyle {
  margin?: Box4
  /** Space above / below only (set by dragging on the canvas). */
  mt?: number
  mb?: number
  ml?: number
  mr?: number
  padding?: Box4
  fontSize?: number
  fontWeight?: number
  lineHeight?: number
  letterSpacing?: number
  color?: string
  bg?: string
  radius?: number
  align?: 'left' | 'center' | 'right'
  /** Size; width unset = auto. Text elements use height as min-height. */
  width?: number
  widthUnit?: 'px' | '%' | 'vw'
  maxWidth?: number
  maxWidthUnit?: 'px' | '%'
  height?: number
  heightUnit?: 'px' | 'vh'
  fit?: 'cover' | 'contain'
  /** SVG icons / images: repaint every color with this one. */
  iconColor?: string
  /** SVG icons / images: per-color overrides, original #rrggbb → new color (wins over iconColor). */
  iconColors?: Record<string, string>
}

export interface Item {
  id: string
  title: string
  text: string
  icon?: string
  /** A card picture (gallery designs, patch 0036). */
  image?: string
  box?: CellBox
  href?: string
  /** Free-form ('custom') sections: element type, parent box id and box layout. */
  node?: NodeType
  parent?: string
  tag?: string
  lay?: NodeLayout
  /** Layout cells of type 'layout': the nested Flexbox / Grid container. */
  sub?: Section
  /** Layout cells holding a dynamic widget (Theme Builder): its settings. */
  dyn?: DynSettings
  /** Cells of a container shown as tabs (content.view 'tabs', patch 0058): the tab's name, ≤ 60 characters. */
  label?: string
}

/** Elementor-style container settings for Flexbox / Grid sections. */
export interface ContainerBox {
  contentWidth: 'boxed' | 'full'
  width: number
  widthUnit: 'px' | '%' | 'vw'
  minHeight: number
  minHeightUnit: 'px' | 'vh'
  direction: 'row' | 'column' | 'row-reverse' | 'column-reverse'
  justify: 'start' | 'center' | 'end' | 'space-between' | 'space-around' | 'space-evenly'
  align: 'stretch' | 'start' | 'center' | 'end'
  wrap: boolean
  stackMobile: boolean
  gapX: number
  gapY: number
  gridCols: number
  gridRows: number
  margin: Box4
  padding: Box4
  borderStyle: 'none' | 'solid' | 'dashed' | 'dotted'
  borderWidth: number
  borderColor: string
  radius: number
  shadow: 'none' | 'sm' | 'md' | 'lg'
  zIndex: number
}

/** Conditional visibility (Go: webbuilder.ShowIf). `field` with a custom field name; the other sources only know set / empty. */
export interface ShowIf {
  what: 'field' | 'image' | 'terms' | 'archive'
  field?: string
  op: 'set' | 'empty' | 'is' | 'not' | 'has' | 'gt' | 'lt'
  /** ≤ 200 characters */
  value?: string
}

export interface SectionStyle {
  palette: PaletteId
  align: 'left' | 'center'
  padding: number
  titleSize: number
  titleWeight?: number
  letterSpacing?: number
  titleColor?: string
  bodySize?: number
  bg?: string
  hideOn: Device[]
  /** Shown only when the page's post (in a post list: the card's post) passes a check (patch 0058). */
  showIf?: ShowIf
  cssId?: string
  /** Custom CSS; the word `selector` targets this section. */
  css?: string
  /** Entrance animation when scrolled into view (preview / live site). */
  anim?: 'none' | 'fade' | 'up' | 'zoom' | 'left'
}

export interface Section {
  id: string
  kind: SectionKind
  name: string
  hidden: boolean
  content: Record<string, string>
  items: Item[]
  style: SectionStyle
  box?: ContainerBox
  els?: Record<string, ElStyle>
  grid?: Partial<GridSettings>
  bg?: Partial<BgSettings>
  /**
   * Per element (els key) × device × state raw CSS (localStyles.ts). Code sections key it by data-wbc
   * id and their host publishes it; every other kind is published by renderStatic (patch 0043).
   */
  local?: LocalStyles
  /**
   * Global classes of the section's elements: element key → class ids (patch 0049; the classes are
   * the site's, DocState.wbClasses in the editor). Builder sections only.
   */
  cls?: Record<string, string[]>
}

export type DecorId = 'none' | 'globe' | 'rings' | 'waves' | 'blob' | 'dots' | 'grid' | 'custom'

/** Section background: base fill + a decorative SVG layer. */
export interface BgSettings {
  type: 'color' | 'gradient' | 'image'
  gradFrom: string
  gradTo: string
  gradAngle: number
  image?: string
  overlay: number
  decor: DecorId
  decorSvg?: string
  decorColor?: string
  decorOpacity: number
  decorScale: number
  decorX: number
  decorY: number
  decorRotate: number
  decorAnim: 'none' | 'spin' | 'float' | 'pulse'
  /** Shape dividers: an SVG edge at the section's top / bottom (see shapes.tsx). */
  shapeTop?: ShapeId
  shapeBottom?: ShapeId
  shapeColor?: string
  /** px, 20–200 (default 64). */
  shapeHeight?: number
  /** Mirror the drawing horizontally. */
  shapeFlip?: boolean
}

export type ShapeId = 'none' | 'wave' | 'curve' | 'slant' | 'triangle' | 'zigzag' | 'clouds'

/** Item grids inside ready-made sections (cards, steps, link lists). */
export interface GridSettings {
  cols: number
  colsT: number
  colsM: number
  gapX: number
  gapY: number
  pad: number
  radius?: number
  bg?: string
  border: boolean
  borderW: number
  borderColor?: string
  shadow: 'none' | 'sm' | 'md' | 'lg'
  showIcon: boolean
  iconSize: number
  iconColor?: string
}

/** An uploaded font: a .woff2 / .woff in the site's uploads (root-relative path), at most MAX_CUSTOM_FONTS per site. */
export interface CustomFont {
  /** Letters, digits, spaces and hyphens, at most 40; never a library family. */
  family: string
  url: string
  /** '100'…'900'; unset = the face serves every weight. */
  weight?: string
}

export interface SiteSettings {
  brand: string
  fontPair: FontPairId
  corners: CornerId
  /** Font library families (fonts.ts); unset = the font pair's heading font / Inter. */
  headingFont?: string
  headingWeight?: number
  bodyFont?: string
  bodyWeight?: number
  /** Font files the site owner uploaded (fonts.ts › customFonts); their families are choosable like library fonts. */
  customFonts?: CustomFont[]
  /** Follows the site style (Pursae Web Builder, siteStyleHost.ts): the host keeps the values above in step with it. */
  global?: boolean
}

export interface DocState {
  sections: Section[]
  site: SiteSettings
  /**
   * The site's global classes (class id → {label: name, v}), an editor-only working copy (patch
   * 0049): the host fills it from Boot.site.classes and saves it apart from the page, never in it.
   */
  wbClasses?: LocalStyles
}

export interface Selection {
  sectionId: string
  el?: string
}

export interface FieldDef {
  key: string
  label: string
  el: ElKind
  multiline?: boolean
  showIf?: (s: Section) => boolean
  /** Basic mode groups fields under this heading (default: Yazılar). */
  group?: string
  hint?: string
}

export interface ItemsDef {
  label: string
  add: string
  titleLabel: string
  textLabel?: string
  titleEl: ElKind
  textEl?: ElKind
  max: number
}

export interface OptionDef {
  key: string
  label: string
  choices: { value: string; label: string }[]
}

export interface KindDef {
  name: string
  icon: LucideIcon
  blurb: string
  fields: FieldDef[]
  items?: ItemsDef
  options?: OptionDef[]
  align: boolean
  spacing: boolean
  pinned?: boolean
}

/* ---------- Theme Builder: dynamic widgets (contract §11.4; same shapes as builder/host/contract.ts) ---------- */
/** One entry of a content widget (DynSettings.rows). */
export interface DynRow {
  title?: string
  text?: string
  image?: string
  href?: string
}

/** Layout cell types that show site or post data (list: DYN_WIDGETS in dynamic/model.ts). */
export type DynWidget =
  | 'site-logo' | 'site-title' | 'site-tagline' | 'nav-menu' | 'search-form' | 'copyright'
  | 'post-title' | 'post-content' | 'post-excerpt' | 'post-image' | 'post-meta' | 'post-terms' | 'post-date' | 'post-author' | 'author-box' | 'post-nav' | 'post-comments' | 'custom-field'
  | 'archive-title' | 'archive-desc' | 'search-query' | 'pagination'
  | 'breadcrumbs' | 'language-switcher' | 'plugin-widget'
  | 'dual-heading' | 'dual-button' | 'team' | 'counter' | 'circle-progress' | 'star-rating' | 'social-share' | 'before-after' | 'toc' | 'flip-box' | 'data-table' | 'icon-box' | 'toggle' | 'logo-carousel' | 'content-carousel'
  | 'shop-products' | 'shop-categories' | 'shop-add-to-cart' | 'shop-cart' | 'shop-mini-cart' | 'shop-notices' | 'shop-cart-page' | 'shop-checkout-page' | 'shop-account' | 'shop-account-page' | 'shop-wishlist'
  | 'product-title' | 'product-images' | 'product-price' | 'product-add-to-cart' | 'product-rating' | 'product-stock' | 'product-meta' | 'product-short-desc' | 'product-content' | 'product-tabs' | 'product-related' | 'product-upsells' | 'product-sale-badge'
  | 'shop-archive-products' | 'shop-archive-title' | 'shop-archive-desc' | 'shop-breadcrumb' | 'shop-filters'

export type ShopCardPart = 'image' | 'badge' | 'category' | 'title' | 'rating' | 'price' | 'stock' | 'excerpt' | 'button' | 'extras'
export type ShopFilter = 'active' | 'search' | 'categories' | 'price' | 'attributes' | 'rating' | 'stock'

export interface DynSettings {
  tag?: 'h1' | 'h2' | 'h3' | 'h4' | 'h5' | 'h6' | 'p' | 'div' | 'span'
  link?: boolean
  /** WordPress date format, /^[A-Za-z ,.:/-]{1,32}$/; '' = the site's date_format. */
  format?: string
  size?: 'thumbnail' | 'medium' | 'large' | 'full'
  /** width / height, 0.2…5 */
  ratio?: number
  fields?: ('date' | 'modified' | 'author' | 'comments' | 'terms')[]
  /** ≤ 8 characters */
  sep?: string
  tax?: string
  location?: string
  menuLayout?: 'row' | 'column' | 'burger'
  /** Container width (px) below which a row menu becomes a burger; 0 = never. */
  burgerAt?: number
  /** 5…100 */
  words?: number
  prefix?: string
  placeholder?: string
  button?: string
  /** ≤ 200 characters */
  empty?: string
  /** custom-field: the field name, /^[A-Za-z0-9_-]{1,64}$/ */
  field?: string
  /** custom-field (default text) */
  as?: 'text' | 'html' | 'image' | 'link' | 'button'
  /** custom-field: text after the value, ≤ 60 characters */
  suffix?: string
  /** plugin-widget: <plugin slug>/<widget id> */
  plugin?: string
  /** plugin-widget: control id → value */
  settings?: Record<string, string | number | boolean>
  /** Content widgets (patch 0053): the main text, ≤ 300 characters */
  text?: string
  /** the highlighted part of the text, or the unit after a number, ≤ 300 */
  accent?: string
  /** a line under the text, ≤ 1000 */
  sub?: string
  /** people, buttons, photos or faces, ≤ 50 */
  rows?: DynRow[]
  /** counter, circle progress, star rating */
  value?: number
  /** circle progress, star rating: the full value; toc: the deepest heading level (2–4) */
  max?: number
  /** social-share */
  networks?: string[]
  /** icon-box: an icon name (icons.ts) or an image URL */
  icon?: string
  /** icon-box */
  hover?: 'none' | 'lift' | 'border' | 'fill'
  /** carousels: seconds per step, 0 = off, ≤ 60 */
  autoplay?: number
  /** data-table: a line per row, cells separated by |; the first line is the heading, ≤ 20000 */
  table?: string
  /** language-switcher: a select; shop-cart: the mini cart in a disclosure panel */
  dropdown?: boolean
  /** language-switcher */
  flags?: boolean
  /** language-switcher (default true) */
  names?: boolean
  /** language-switcher */
  hideCurrent?: boolean
  /** shop-products */
  source?: 'recent' | 'featured' | 'sale' | 'best-selling' | 'top-rated' | 'ids'
  /** 1…6 */
  columns?: number
  /** 1…24 */
  limit?: number
  orderBy?: 'date' | 'title' | 'price' | 'price-desc' | 'popularity' | 'rating' | 'rand' | 'menu_order'
  order?: 'desc' | 'asc'
  /** product_cat ids, SHOP_IDS_PATTERN */
  cats?: string
  /** product_tag ids */
  tags?: string
  /** product ids (source 'ids') */
  ids?: string
  /** product.* widgets, shop-add-to-cart: a product id; 0 / absent = the current product */
  product?: number
  paginate?: boolean
  showPrice?: boolean
  hideEmpty?: boolean
  /** shop-categories: '' every level, '0' top level, or a category id */
  parent?: string
  showTotal?: boolean
  /** product-images: false = the featured image only */
  gallery?: boolean
  /** shop-products, shop-archive-products: the card's parts in order; empty = the store's card (patch 0055) */
  card?: ShopCardPart[]
  /** the same widgets (default grid) */
  view?: 'grid' | 'list' | 'carousel'
  /** shop-filters, in order; empty = all */
  filters?: ShopFilter[]
  /** shop-wishlist: the list itself instead of a link */
  list?: boolean
}

/** Section.content keys of a 'loop' section (all strings); card = items[0].sub, grid = section.grid. */
export interface LoopContent {
  /** how the cards are laid out, default grid (patch 0058) */
  view?: 'grid' | 'list' | 'carousel' | 'timeline'
  source?: 'main' | 'query' | 'related'
  postType?: string
  /** '1'…'24' */
  perPage?: string
  orderBy?: 'date' | 'modified' | 'title' | 'menu_order' | 'comment_count' | 'rand'
  order?: 'desc' | 'asc'
  /** 'category:12,post_tag:4', ≤ 20 pairs */
  terms?: string
  /** '<user id>' | '' */
  author?: string
  exclude?: 'current' | ''
  /** '0'…'50' */
  offset?: string
  /** source main only */
  pagination?: 'numbers' | 'prev-next' | 'none'
  empty?: string
}

/** PageSettings.layout: 'site' = header / footer templates around the doc, 'canvas' = the doc is the whole page. */
export type PageLayout = 'site' | 'canvas'

export type CellType = '' | 'heading' | 'text' | 'button' | 'image' | 'layout' | DynWidget
export type LayoutType = 'flex' | 'grid'

export interface Structure {
  id: string
  cols: number
  rows: number
  /** [x, y, w, h] in grid units */
  cells: [number, number, number, number][]
  arrow?: 'down' | 'right'
}

export interface Payload {
  kind: SectionKind
  label: string
  content?: Record<string, string>
  /** When dropped into a layout cell, the cell becomes this type. */
  cell?: CellType
  /** Settings of that dynamic cell instead of the widget's defaults (a plugin's widget, patch 0052). */
  dyn?: DynSettings
  /** A saved component: inserted as a fresh copy. */
  section?: Section
  /** A library design of `kind` the new section starts with (patch 0030). */
  variant?: string
  /** Items the new section starts with instead of the kind's defaults (patch 0030). */
  items?: Pick<Item, 'title' | 'text' | 'image'>[]
  /** One element that is drawn as a section (video, tabs): with a container cell selected it goes into that cell. */
  nest?: boolean
  /** A field of the custom form design: added to the selected custom form, else a new form with it. */
  field?: FormFieldType
}

export interface PageSettings {
  title: string
  slug: string
  description: string
  indexable: boolean
  /** Theme Builder (contract §11.4); absent = canvas when the doc has a top-level nav / footer, else site. */
  layout?: PageLayout
  /**
   * The page's own site header / footer while its layout is site (patch 0047): absent follows the
   * display conditions, 'none' shows none, a template id (decimal string) shows that template.
   */
  header?: string
  footer?: string
}

/** A published header or footer template a page may pick (BuilderHost.partChoices). */
export interface PartChoice {
  id: number
  title: string
  /** layout: a site layout, whose top or bottom region fills the header or the footer (patch 0048). */
  type: 'header' | 'footer' | 'layout'
}

export interface SavedComponent {
  id: string
  name: string
  section: Section
}

/* ---------- Free-form sections (site clones, custom compositions) ---------- */
/**
 * A 'custom' section stores a tree in `items`: every item is a node with `parent` pointing at a
 * box item (none = top level). Text lives in `title` (image / icon: the URL, `text` = alt), the
 * element style in `els['items.<id>.title']`, so editing, styling and undo reuse the usual actions.
 */
export type NodeType = 'box' | 'heading' | 'text' | 'button' | 'link' | 'image' | 'icon' | 'input' | 'divider'

export interface NodeLayout {
  /** Boxes: how children flow. */
  dir?: 'row' | 'column' | 'grid'
  cols?: number
  /** Grids: columns on tablets and phones (default: derived from cols). */
  colsT?: number
  colsM?: number
  gap?: number
  gapY?: number
  align?: 'start' | 'center' | 'end' | 'stretch'
  justify?: 'start' | 'center' | 'end' | 'space-between'
  wrap?: boolean
  /** Rows: stack children vertically on narrow screens. */
  stack?: boolean
  /** Rows wider than their box (marquees, logo strips): stay on one line and clip the overflow. */
  clip?: boolean
  /** Navigation link rows: replaced by a hamburger icon on small screens. */
  menu?: boolean
  /** Placement inside the parent box. */
  self?: 'start' | 'center' | 'end' | 'stretch'
  /** Share of the parent row's width (%). */
  basis?: number
  /** Images: width / height. */
  ratio?: number
  /** Images: width / height on phones (patch 0017). */
  ratioM?: number
  /** Row cells: share of the row on phones (%; patch 0017). */
  basisM?: number
}

/** Phone-width values of a free-form node (an imported design's own mobile sizes); unset = automatic scaling. */
export interface ElStyleMobile {
  fontSize?: number
  lineHeight?: number
  padding?: Box4
  /** Not shown on phones. */
  hide?: boolean
}

/** Extra element styles used by free-form sections (merged into ElStyle). */
export interface ElStyle {
  /** Free-form nodes: sizes on phones (patch 0017). */
  m?: ElStyleMobile
  /** Font family name, or '@heading' / '@body' for the site fonts (fonts.ts). */
  font?: string
  border?: string
  shadow?: string
  transform?: 'none' | 'uppercase' | 'lowercase' | 'capitalize'
  /** false = force upright (e.g. on an italic accent line). */
  italic?: boolean
  underline?: boolean
  /** CSS background-image list (url(...) / gradients) with matching size / position lists. */
  bgImage?: string
  bgSize?: string
  bgPos?: string
  list?: string
  opacity?: number
}

/** Icons of ready-made sections ("items.<id>.icon" / "icon"): glyph + optional tile. `iconColor` = glyph color, `bg` / `radius` = tile. */
export interface ElStyle {
  iconSize?: number
  tile?: boolean
  tileSize?: number
  /** Tile color strength, 0–100 %. */
  tileOpacity?: number
  hide?: boolean
}

/* ---------- Motion effects (see motion.ts) ---------- */
export type EntranceId =
  | 'none'
  | 'fade'
  | 'fade-up'
  | 'fade-down'
  | 'fade-left'
  | 'fade-right'
  | 'zoom-in'
  | 'zoom-out'
  | 'slide-up'
  | 'slide-left'
  | 'slide-right'
  | 'blur'
  | 'flip'
  | 'bounce'
export type EasingId = 'smooth' | 'ease' | 'ease-out' | 'ease-in-out' | 'spring' | 'linear'
export type HoverId = 'none' | 'lift' | 'glow' | 'scale'

/** Entrance (on scroll into view), scroll-driven and hover effects. Every field is optional; see MOTION_DEFAULTS. */
export interface MotionSettings {
  entrance?: EntranceId
  /** ms */
  duration?: number
  delay?: number
  easing?: EasingId
  /** Play every time it scrolls into view (default: once). */
  repeat?: boolean
  /** Sections: animate the child blocks / cards one after another. */
  stagger?: boolean
  staggerDelay?: number
  /** -100…100, 0 = off. */
  parallax?: number
  parallaxTarget?: 'bg' | 'content'
  scrollFade?: boolean
  scrollScale?: boolean
  sticky?: boolean
  hover?: HoverId
  hoverTarget?: 'self' | 'items'
}

export interface SectionStyle {
  motion?: MotionSettings
}

/** Elements: entrance animation only. */
export interface ElStyle {
  motion?: MotionSettings
}

/**
 * Visibility of any element (see ElVisibility.tsx): `hide` = dimmed in the editor, not on the live page;
 * `removed` = a deleted fixed field of a ready-made section (title, image…), gone everywhere until restored.
 */
export interface ElStyle {
  removed?: boolean
  /** Links and buttons: the link opens in a new tab. */
  blank?: boolean
}
