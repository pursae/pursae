/**
 * Theme Builder sample data the editor draws dynamic widgets with (contract §11.6, DynContext).
 * The embedding host supplies it (BuilderHost.dynamic); the shapes are the same as
 * builder/host/contract.ts. Type-only module: host.ts imports it.
 */

/** Preview object: post:<id> | term:<tax>:<id> | author:<id> | type:<ptype> | search:<q> | front | home | 404 | latest. */
export type PreviewObject = string

export interface DynImage {
  url: string
  width: number
  height: number
  alt: string
}

export interface DynPost {
  id: number
  type: string
  title: string
  url: string
  excerpt: string
  /** UGC-sanitized by the host; shown read-only. */
  contentHtml: string
  /** RFC 3339 */
  date: string
  /** date in the site's date_format */
  dateText: string
  modified: string
  modifiedText: string
  author: { name: string; url: string; avatar: string; bio: string }
  image: DynImage | null
  terms: Record<string, { name: string; url: string }[]>
  commentsCount: number
  commentsUrl: string
  /** Custom fields a custom-field widget can show; absent without any. */
  fields?: DynField[]
}

/** One custom field of a DynPost (Pursae Custom Fields). */
export interface DynField {
  name: string
  label: string
  type: string
  /** plain text value, '' when unset */
  text: string
  url: string
  /** sanitized markup of a text value */
  html: string
}

export interface DynMenuItem {
  id: number
  label: string
  url: string
  current: boolean
  /** Always [] in v1 (top level only). */
  children: DynMenuItem[]
}

export interface MenuLocation {
  slug: string
  name: string
}

export type DynViewKind = 'single' | 'page' | 'front-page' | 'home' | 'archive' | 'search' | '404'

export interface DynContext {
  object: PreviewObject
  site: { title: string; tagline: string; home: string; logo: DynImage | null; year: string }
  locations: MenuLocation[]
  menus: Record<string, DynMenuItem[]>
  view: { kind: DynViewKind; archiveTitle: string; archiveDesc: string; search: string; total: number }
  post: DynPost | null
  posts: DynPost[]
  pagination: { current: number; total: number }
  /** Pursae Commerce sample data; null (or absent) while it is off. */
  shop?: DynShop | null
  /** Pursae Multi Language languages; [] (or absent) while it is off. */
  languages?: DynLanguage[] | null
}

export interface DynLanguage {
  slug: string
  name: string
  /** emoji, '' without one */
  flag: string
  url: string
  current: boolean
}

export interface DynProduct {
  id: number
  type: string
  title: string
  url: string
  sku: string
  /** the store's price markup (trusted) */
  priceHtml: string
  onSale: boolean
  inStock: boolean
  stockHtml: string
  rating: number
  ratingCount: number
  /** UGC-sanitized */
  shortHtml: string
  /** UGC-sanitized */
  contentHtml: string
  image: DynImage | null
  gallery: DynImage[]
  /** product_cat ids */
  categories: number[]
  addToCartText: string
}

export interface DynProductCat {
  id: number
  name: string
  url: string
  count: number
  parent: number
  image: DynImage | null
}

export interface DynShop {
  /** the preview product (single-product template, product doc), null elsewhere */
  product: DynProduct | null
  products: DynProduct[]
  categories: DynProductCat[]
  cart: { count: number; subtotalHtml: string }
  shopUrl: string
  cartUrl: string
  checkoutUrl: string
}

/* ---------- Template mode (contract §11.7, TemplateBoot) ---------- */

export type TemplateType = 'header' | 'footer' | 'single-post' | 'single-page' | 'single' | 'single-product' | 'front-page' | 'archive' | 'product-archive' | 'search-results' | 'error-404' | 'popup' | 'layout'

/** Starter design of a new template (dynamic/starters.ts STARTER_IDS). */
export type StarterId = 'blank' | 'layout' | 'header' | 'footer' | 'single' | 'archive' | 'search' | 'product' | 'product-archive'

export interface TemplatePreview {
  object: PreviewObject
  /** e.g. "Post: Hello world" */
  label: string
  /** Front URL of the object with ?wb_template_preview=<id>. */
  url: string
}

/** What the host reports while the edited document is a Theme Builder template. */
export interface TemplateBoot {
  type: TemplateType
  conditions: string[]
  priority: number
  /** Loaded when the template's doc is empty. */
  starter: StarterId
  preview: TemplatePreview
  /** Appearance › Theme Builder */
  manageUrl: string
  /**
   * The template renders on the site (published and enabled). false: Publish stays available
   * when the editor opens, whatever doc was loaded. Absent: treated as live.
   */
  live?: boolean
}

/* ---------- Plugin widgets (patch 0052; same shapes as builder/host/contract.ts PluginWidget) ---------- */

export interface PluginControl {
  id: string
  label: string
  /** text | textarea | number | checkbox | select | radio | email | url | password | color | date */
  type: string
  description?: string
  placeholder?: string
  default?: unknown
  options?: { value: string; label: string }[]
  min?: number
  max?: number
  rows?: number
}

export interface PluginWidgetInfo {
  /** <plugin slug>/<id> */
  type: string
  plugin: string
  title: string
  description: string
  icon: string
  /** panel heading, '' = the general plugin group */
  category?: string
  version?: string
  controls: PluginControl[]
  /** the widget's own stylesheets, for the canvas */
  styles?: string[]
}
