/**
 * Small formatting helpers for drawing sample data the way the server fills placeholders
 * (WordPress date formats, trimmed excerpts, term lists, pagination, safe HTML).
 */
import { liveHref } from '../live/ctx'
import type { DynPost } from './types'

export const escapeHtml = (v: string) => v.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;')

/** DynSettings.format rule (contract §11.4). */
export const DATE_FORMAT_RE = /^[A-Za-z ,.:/-]{1,32}$/

const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']
const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']
const pad = (n: number) => String(n).padStart(2, '0')
const suffix = (d: number) => (d % 10 === 1 && d !== 11 ? 'st' : d % 10 === 2 && d !== 12 ? 'nd' : d % 10 === 3 && d !== 13 ? 'rd' : 'th')

/**
 * An RFC 3339 date in a WordPress (PHP) date format, in the date's own offset; `fallback` (the
 * site's date_format text the host sent) when there is no custom format. English names: the
 * server formats with the site's locale.
 */
export function formatDate(iso: string, format: string | undefined, fallback: string): string {
  if (!format || !DATE_FORMAT_RE.test(format)) return fallback
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})/.exec(iso)
  if (!m) return fallback
  const [Y, Mo, D, H, Mi, S] = m.slice(1).map(Number)
  const dow = new Date(Date.UTC(Y, Mo - 1, D)).getUTCDay()
  const h12 = H % 12 || 12
  const map: Record<string, string> = {
    d: pad(D), j: String(D), S: suffix(D), D: DAYS[dow].slice(0, 3), l: DAYS[dow], N: String(dow || 7), w: String(dow),
    F: MONTHS[Mo - 1], M: MONTHS[Mo - 1].slice(0, 3), m: pad(Mo), n: String(Mo),
    Y: String(Y), y: String(Y).slice(2),
    a: H < 12 ? 'am' : 'pm', A: H < 12 ? 'AM' : 'PM', g: String(h12), G: String(H), h: pad(h12), H: pad(H), i: pad(Mi), s: pad(S),
  }
  return [...format].map((c) => map[c] ?? c).join('')
}

/** The first `words` words of a plain text, with an ellipsis when cut (WordPress wp_trim_words). */
export function trimWords(text: string, words: number | undefined): string {
  const n = Math.min(100, Math.max(5, words ?? 55))
  const all = text.trim().split(/\s+/).filter(Boolean)
  return all.length > n ? `${all.slice(0, n).join(' ')}…` : all.join(' ')
}

/** Escaped term links of one taxonomy joined by `sep` (the server's post.terms markup). */
export function termsHtml(post: DynPost | null, tax: string, sep: string): string {
  return (post?.terms[tax] ?? []).map((x) => `<a href="${escapeHtml(liveHref(x.url) ?? '#')}" rel="tag">${escapeHtml(x.name)}</a>`).join(escapeHtml(sep))
}

/** Previous / next post links like WordPress' the_post_navigation(). */
export function postNavHtml(post: DynPost | null, posts: DynPost[]): string {
  if (!post) return ''
  const i = posts.findIndex((p) => p.id === post.id)
  const prev = i >= 0 ? posts[i + 1] : undefined
  const next = i > 0 ? posts[i - 1] : undefined
  const link = (p: DynPost | undefined, cls: string, rel: string, text: (t: string) => string) =>
    p ? `<div class="${cls}"><a href="${escapeHtml(liveHref(p.url) ?? '#')}" rel="${rel}">${text(escapeHtml(p.title))}</a></div>` : ''
  const body = link(prev, 'nav-previous', 'prev', (x) => `← ${x}`) + link(next, 'nav-next', 'next', (x) => `${x} →`)
  return body ? `<nav class="navigation post-navigation" aria-label="Posts"><div class="nav-links">${body}</div></nav>` : ''
}

/** Page links like WordPress' paginate_links() (numbers) or previous / next only. */
export function paginationHtml(p: { current: number; total: number }, kind: 'numbers' | 'prev-next' = 'numbers'): string {
  const total = Math.max(1, p.total)
  const cur = Math.min(total, Math.max(1, p.current))
  if (total < 2) return ''
  const a = (n: number, cls: string, text: string) => `<a class="${cls}" href="#page-${n}">${text}</a>`
  const out: string[] = []
  if (cur > 1) out.push(a(cur - 1, 'prev page-numbers', '← Previous'))
  if (kind === 'numbers') {
    for (let n = 1; n <= total; n++) {
      if (n === cur) out.push(`<span aria-current="page" class="page-numbers current">${n}</span>`)
      else if (n === 1 || n === total || Math.abs(n - cur) <= 1) out.push(a(n, 'page-numbers', String(n)))
      else if (out[out.length - 1] !== '<span class="page-numbers dots">…</span>') out.push('<span class="page-numbers dots">…</span>')
    }
  }
  if (cur < total) out.push(a(cur + 1, 'next page-numbers', 'Next →'))
  return out.join('')
}

const DROP_ELEMENTS = 'script,style,iframe,frame,object,embed,form,input,button,textarea,select,link,meta,base,template,noscript'
const URL_ATTRS = new Set(['href', 'src', 'action', 'formaction', 'xlink:href', 'poster', 'srcset'])

/**
 * Defence in depth for post content shown in the editor: the host already sends it sanitized
 * (UGC policy); this drops anything active anyway. Outside a browser (fixtures) only the
 * element and handler patterns are removed.
 */
export function cleanHtml(raw: string): string {
  if (!raw) return ''
  if (typeof DOMParser === 'undefined') {
    return raw
      .replace(/<(script|style|iframe|object|embed|template|noscript)\b[\s\S]*?<\/\1\s*>/gi, '')
      .replace(/<(?:script|style|iframe|object|embed|link|meta|base)\b[^>]*>/gi, '')
      .replace(/\s+on[a-z]+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)/gi, '')
  }
  const doc = new DOMParser().parseFromString(`<!doctype html><body>${raw}`, 'text/html')
  doc.body.querySelectorAll(DROP_ELEMENTS).forEach((n) => n.remove())
  for (const el of Array.from(doc.body.querySelectorAll('*'))) {
    for (const a of Array.from(el.attributes)) {
      const name = a.name.toLowerCase()
      if (name.startsWith('on') || name === 'style' || name.startsWith('data-wb')) el.removeAttribute(a.name)
      else if (URL_ATTRS.has(name) && (name === 'srcset' ? /javascript:/i.test(a.value) : liveHref(a.value) === undefined && !/^data:image\//i.test(a.value.trim()))) el.removeAttribute(a.name)
    }
  }
  return doc.body.innerHTML
}
