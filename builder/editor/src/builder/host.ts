/**
 * Host seam: everything the builder needs from the page that embeds it.
 *
 * The builder never talks to storage, a server, a media library or a font CDN directly; it asks
 * the current host. `standaloneHost` keeps the original behaviour (localStorage, blob: uploads,
 * Google Fonts, a simulated publish), so the app still runs on its own. An embedding CMS sets its
 * own host before the first render, either with setHost() or by assigning
 * `window.__WEB_BUILDER_HOST__`.
 *
 * Keep this file free of React and of runtime imports: hosts import it on its own.
 */
import type { ReactNode } from 'react'
import type { LocalStyles } from './localStyles'
import type { DocState, PageSettings, PartChoice } from './types'
import type { LucideIcon } from 'lucide-react'
import type { DynContext, PluginWidgetInfo, TemplateBoot } from './dynamic/types'

/* ---------- Local persistence (used by the standalone host) ---------- */
export const STORE_KEY = 'pursae-builder:v2'

export function loadJSON<T>(key: string, fallback: T): T {
  try {
    const raw = localStorage.getItem(key)
    return raw ? (JSON.parse(raw) as T) : fallback
  } catch {
    return fallback
  }
}

export function saveJSON(key: string, value: unknown) {
  try {
    localStorage.setItem(key, JSON.stringify(value))
  } catch {
    /* storage full or unavailable: keep working in memory */
  }
}

/* ---------- Media ---------- */

/** 'font': a .woff2 / .woff file (uploaded fonts, fonts.ts). */
export type MediaKind = 'image' | 'font'

/** A stored media file. `url` is what goes into the document. */
export interface MediaAsset {
  url: string
  id?: number
  alt?: string
  width?: number
  height?: number
}

export interface BuilderHostMedia {
  /** Stores a file the user chose from their computer and returns where it now lives. */
  upload(file: File, kind: MediaKind): Promise<MediaAsset>
  /** Optional media library dialog; null when the user cancels. Absent = no library button. */
  pick?(kind: MediaKind): Promise<MediaAsset | null>
  /**
   * Reads an .svg file the user chose; the markup is inlined into the document, so a host can
   * enforce its own size or content rules here (reject by throwing an Error with a message).
   */
  readSvg(file: File): Promise<string>
}

/* ---------- Storage (per-user editor preferences) ---------- */

/**
 * Small per-user preferences (saved components, onboarding flags, recent fonts, …). Keys are short
 * names like "flags"; the host namespaces them. Synchronous on purpose: they seed initial state.
 */
export interface BuilderHostStorage {
  get<T>(key: string, fallback: T): T
  set(key: string, value: unknown): void
}

/* ---------- Publish / forms / AI ---------- */

export interface PublishInput {
  doc: DocState
  page: PageSettings
}

export interface PublishResult {
  /** Toast text instead of the default "published" message (e.g. "Submitted for review"). */
  message?: string
  /** The status the host stored (publish, future, pending, private, draft); updates the top bar label. */
  status?: string
}

export interface FormResult {
  ok: boolean
  message: string
}

export interface BuilderHostAi {
  /** false: no AI mode, no AI chip, no AI settings, no AI requests. */
  enabled: boolean
  /** Base URL the LLM client calls instead of the provider APIs; undefined = call providers directly. */
  llmBase?: string
  /** The host holds the provider keys: the browser never asks for or sends one. */
  serverKeys: boolean
  /** AI tools may write html sections and custom CSS. */
  allowCode: boolean
  /** Image search endpoint; undefined = the built-in dev endpoint. */
  imagesEndpoint?: string
  /** Clone-site endpoint; undefined = the built-in dev endpoint, null = clone is unavailable. */
  cloneEndpoint?: string | null
}

/* ---------- Page switcher ---------- */

/** One thing the editor can switch to (the page switcher in the top bar). */
export interface NavItem {
  id: number
  title: string
  /** Group heading ("Templates", "Pages", …). */
  group: string
  kind: 'template' | 'post'
  /** Template type label ("Header", …) or post status; shown next to the title. */
  detail?: string
  /** WordPress status: publish, draft, pending, private, future. */
  status: string
  /** Where the item opens in the builder. */
  editUrl: string
  disabled?: boolean
}

/** A page or post a link can go to; `url` is a path on this site, or the full address of another one. */
export interface LinkTarget {
  title: string
  url: string
}

/** A published popup a link can open. */
export interface PopupChoice {
  id: number
  title: string
}

/* ---------- The host ---------- */

/** An entry of the command search that belongs to the host. words: other names it is found by. */
export interface HostCommand {
  id: string
  label: string
  hint?: string
  words?: string
  icon: LucideIcon
  run: () => void
}

export interface BuilderHost {
  /** The stored document, unvalidated (the builder runs it through normalizeDoc); null = start fresh. */
  loadDoc(): unknown
  /** Stored page settings, or null for the defaults. */
  loadPage(): Partial<PageSettings> | null
  /** Autosave of the working copy. A rejected promise is shown to the user and retried on the next change. */
  saveDraft(doc: DocState, page: PageSettings): void | Promise<void>
  /** Debounce of saveDraft in milliseconds (default 500). */
  autosaveDelay?: number
  /** Makes the current document live. Reject with an Error whose message the user should see. */
  publish(input: PublishInput): Promise<PublishResult | void>
  storage: BuilderHostStorage
  media: BuilderHostMedia
  /** Google Fonts CSS2-compatible endpoint (…/css2) used to load fonts in the editor. */
  fontsCss: string
  /** Absolute site home URL, no trailing slash. */
  siteUrl: string
  /** Where the logo in the top bar leads (back to the CMS); undefined = the logo is not a link. */
  exitUrl?: string
  /** Sends a form section's fields; used by live pages and previews. */
  submitForm(sectionId: string, fields: Record<string, string>): Promise<FormResult>
  /** AI integration; absent = AI disabled. */
  ai?: BuilderHostAi
  /** BCP 47 or WordPress-style locale of the editor UI (e.g. "tr", "en_US"). */
  locale: string
  /**
   * Theme Builder: the sample data dynamic widgets are drawn with in the editor (contract §11.6).
   * Must return the same object until the data changes. Absent = the built-in sample
   * (dynamic/sample.ts). Published output never contains it: live mode emits placeholders only.
   */
  dynamic?(): DynContext
  /** Calls `cb` whenever dynamic() changes (e.g. "Preview as"); returns the unsubscribe function. */
  onDynamic?(cb: (ctx: DynContext) => void): () => void
  /** Web Builder widgets of the site's plugins (patch 0052); must not change while the editor is open. */
  pluginWidgets?: PluginWidgetInfo[]
  /** The HTML a visitor gets for a plugin widget with these settings (rejects when it cannot be drawn). */
  renderPluginWidget?(type: string, settings: Record<string, unknown>, signal?: AbortSignal): Promise<string>
  /**
   * Theme Builder template mode (contract §11.7): the template being edited, null / absent for an
   * ordinary page. Read once when the editor starts; must not change afterwards. In template mode
   * the editor starts an empty doc from `starter`, nav and footer sections are not pinned, page
   * settings show only the title and the Post, Archive and Search widget groups are offered.
   */
  template?(): TemplateBoot | null
  /**
   * The site's theme draws header and footer templates around pages (Hello Pursae): page settings
   * offer PageSettings.layout, and a new page starts without nav and footer, with layout 'site'.
   */
  themeParts?: boolean
  /** The published header and footer templates a page may pick instead of the conditions' winner (patch 0047). */
  partChoices?: PartChoice[]
  /** Pages and posts of the site by name, for the link fields; absent = no search is offered. */
  searchContent?(query: string): Promise<LinkTarget[]>
  /** The site's published popups, which a link can open. */
  popups?: PopupChoice[]
  /**
   * Whether this user may change the site's global classes (patch 0049); applying an existing class
   * to an element needs no more than editing the page.
   */
  classesEditable?: boolean
  /** The site's global classes as stored (class id → {label, v}); the doc's wbClasses once edited. */
  classes?: LocalStyles
  /**
   * A new page's own content (HTML written in another editor, e.g. WordPress), or null: the editor
   * starts from it as one code section instead of an empty page (patch 0026).
   */
  startContent?(): string | null
  /**
   * The host's own controls in the top bar (template type badge, display conditions, preview
   * picker, …). Rendered inside the builder's React tree, so it may use the builder's hooks.
   */
  topBarExtra?(): ReactNode
  /**
   * Runs when the user asks to publish, before publish(); resolve false to cancel quietly (e.g. the
   * host first opens its display conditions dialog). A rejection is shown like a publish error.
   */
  beforePublish?(input: PublishInput): boolean | Promise<boolean>
  /**
   * Extra rows of the page switcher's dropdown, under its settings row (the host's template controls:
   * display conditions, preview picker). close() closes the dropdown.
   */
  switcherExtra?(close: () => void): ReactNode
  /**
   * Extra rows of the builder menu (the product name in the top bar), under "Back to the dashboard":
   * the host's site settings. close() closes the menu.
   */
  menuExtra?(close: () => void): ReactNode
  /** The host's commands for the command search (⌘K): what its menu rows open, read when the search opens. */
  commands?(): HostCommand[]
  /**
   * WordPress status of the document when the editor opened (publish, future, pending, private,
   * draft, auto-draft). Absent = unknown: the top bar labels the page by unpublished changes only.
   */
  pageStatus?: string
  /**
   * The document opened from an autosaved draft that differs from the published version: Publish
   * starts enabled (otherwise restored changes looked already published until the next edit).
   */
  restoredDraft?: boolean
  /**
   * Host-side changes the next publish sends although the doc and the page settings did not change
   * (a new or cleared schedule date, a page awaiting review that this user may publish): Publish is
   * enabled while get() is true. subscribe() calls back when it may have changed.
   */
  publishPending?: { get(): boolean; subscribe(cb: () => void): () => void }
  /** Id of the document being edited; marks it in the page switcher. */
  currentId?: number
  /** The page switcher's list (templates, pages, posts); absent = the top bar title opens page settings. */
  navigator?(): Promise<NavItem[]>
  /** Runs before the editor navigates to another item: send pending changes (autosave flush). */
  beforeLeave?(): Promise<void>
}

export const AI_DISABLED: BuilderHostAi = Object.freeze({ enabled: false, serverKeys: false, allowCode: false, cloneEndpoint: null })

/* ---------- Standalone host (original behaviour) ---------- */

const NS = 'pursae-builder:'
const PAGE_KEY = 'page'

export const standaloneHost: BuilderHost = {
  loadDoc: () => loadJSON<unknown>(STORE_KEY, null),
  loadPage: () => loadJSON<Partial<PageSettings> | null>(NS + PAGE_KEY, null),
  saveDraft(doc, page) {
    saveJSON(STORE_KEY, doc)
    saveJSON(NS + PAGE_KEY, page)
  },
  autosaveDelay: 500,
  publish: () => new Promise<void>((resolve) => window.setTimeout(resolve, 1300)),
  storage: {
    get: (key, fallback) => loadJSON(NS + key, fallback),
    set: (key, value) => saveJSON(NS + key, value),
  },
  media: {
    upload: async (file) => ({ url: URL.createObjectURL(file) }),
    readSvg: (file) => file.text(),
  },
  fontsCss: 'https://fonts.googleapis.com/css2',
  siteUrl: 'https://pursae.dev',
  submitForm: async () => ({ ok: true, message: '' }),
  ai: { enabled: true, serverKeys: false, allowCode: true },
  locale: 'tr',
}

/* ---------- Current host ---------- */

declare global {
  interface Window {
    /** A host installed by the embedding page before the builder loads. */
    __WEB_BUILDER_HOST__?: BuilderHost
  }
}

let current: BuilderHost | null = null

/** Installs the host. Call before the builder first renders; later calls do not re-run loaders. */
export function setHost(host: BuilderHost) {
  current = host
}

/** The current host: setHost(), else window.__WEB_BUILDER_HOST__, else the standalone host. */
export function getHost(): BuilderHost {
  if (!current) current = (typeof window !== 'undefined' && window.__WEB_BUILDER_HOST__) || standaloneHost
  return current
}

/** The host's AI settings, AI_DISABLED when it has none. */
export const hostAi = (h: BuilderHost = getHost()): BuilderHostAi => h.ai ?? AI_DISABLED

/** The template being edited (template mode), else null. */
export const hostTemplate = (h: BuilderHost = getHost()): TemplateBoot | null => h.template?.() ?? null

/** Pages may use the theme's header and footer templates (PageSettings.layout applies). */
export const hostThemeParts = (h: BuilderHost = getHost()): boolean => !!h.themeParts && !hostTemplate(h)

/** The header or footer templates a page may pick (patch 0047). */
/** The header or footer templates a page may pick, then the site layouts (whose region fills it). */
export const hostPartChoices = (type: PartChoice['type'], h: BuilderHost = getHost()): PartChoice[] =>
  hostThemeParts(h) ? (h.partChoices ?? []).filter((c) => c.type === type || c.type === 'layout').sort((a, b) => Number(a.type === 'layout') - Number(b.type === 'layout')) : []

/** Whether the site's global classes can be created, renamed, edited and deleted here. */
export const hostClassesEditable = (h: BuilderHost = getHost()): boolean => !!h.classesEditable

/** The site's classes the editor shows: the document's working copy, else the stored ones. */
export const docClasses = (doc: Pick<DocState, 'wbClasses'>, h: BuilderHost = getHost()): LocalStyles | undefined => doc.wbClasses ?? h.classes

/** The new page's own content to start from (BuilderHost.startContent), else null. */
export const hostStartContent = (h: BuilderHost = getHost()): string | null => (hostTemplate(h) ? null : (h.startContent?.() ?? null))

/** Site URL without the scheme, for display ("example.com/path"). */
export const siteLabel = (h: BuilderHost = getHost()) => h.siteUrl.replace(/^[a-z][a-z0-9+.-]*:\/\//i, '').replace(/\/+$/, '')
