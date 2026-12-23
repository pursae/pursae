import { createElement, useId, type CSSProperties, type ReactNode } from 'react'
import { ChevronDown, Mail, MessageCircle, MoveHorizontal, Send, Star, User } from 'lucide-react'
import { liveHref } from '../live/ctx'
import { t } from '../i18n'
import type { DynRow, DynSettings, DynWidget } from '../types'
import { SocialIcon } from '../variants/social'
import type { DynMode } from './ctx'
import { Strip, stripStyle } from './strip'
import { ICON_SET, isIconUrl } from '../icons'

/*
 * Content widgets (patch 0053): cells whose settings hold their own text and photos. They publish
 * plain markup; counters, the before / after handle, the table of contents and share links are
 * completed by the runtime (feature "media") and stay readable without it.
 */

const MUTED: CSSProperties = { color: 'var(--muted)' }
const HEAD: CSSProperties = { fontFamily: 'var(--f-head)', fontWeight: 600 }
const SOFT = 'color-mix(in srgb, var(--fg) 6%, transparent)'
const PRIMARY: CSSProperties = { background: 'var(--btn-bg)', color: 'var(--btn-fg)', borderRadius: 'var(--r-btn)' }
const OUTLINE: CSSProperties = { boxShadow: 'inset 0 0 0 1.5px var(--line)', borderRadius: 'var(--r-btn)' }

export const SHARE: Record<string, { name: string; icon: ReactNode }> = {
  facebook: { name: 'Facebook', icon: <SocialIcon name="facebook" /> },
  x: { name: 'X', icon: <SocialIcon name="x" /> },
  linkedin: { name: 'LinkedIn', icon: <SocialIcon name="linkedin" /> },
  whatsapp: { name: 'WhatsApp', icon: <MessageCircle size={18} strokeWidth={1.7} aria-hidden /> },
  telegram: { name: 'Telegram', icon: <Send size={18} strokeWidth={1.7} aria-hidden /> },
  pinterest: { name: 'Pinterest', icon: <SocialIcon name="pinterest" /> },
  reddit: { name: 'Reddit', icon: <span aria-hidden className="text-[15px] font-bold">r/</span> },
  email: { name: 'E-mail', icon: <Mail size={18} strokeWidth={1.7} aria-hidden /> },
}

const num = (v: number | undefined, d = 0) => (typeof v === 'number' && Number.isFinite(v) ? v : d)

/** 1234567.5 with `sep` between thousands (the runtime writes the same while counting). */
export function groupNumber(v: number, sep: string): string {
  const [i, f] = String(Math.round(v * 100) / 100).split('.')
  return i.replace(/\B(?=(\d{3})+$)/g, sep) + (f ? (sep === '.' ? ',' : '.') + f : '')
}

export const tableRows = (src: string | undefined): string[][] =>
  (src ?? '')
    .split('\n')
    .filter((l) => l.trim())
    .slice(0, 200)
    .map((l) => l.split('|').map((c) => c.trim()).slice(0, 20))

function Photo({ row, className, style }: { row: DynRow | undefined; className: string; style?: CSSProperties }) {
  if (row?.image) return <img src={row.image} alt={row.title ?? ''} loading="lazy" className={`${className} object-cover`} style={style} />
  return (
    <span className={`${className} grid place-items-center`} style={{ ...style, background: SOFT, ...MUTED }}>
      <User size={26} strokeWidth={1.4} aria-hidden />
    </span>
  )
}

function Face({ row, back }: { row: DynRow | undefined; back?: boolean }) {
  return (
    <div
      className={`absolute inset-0 flex flex-col items-center justify-center gap-2 overflow-hidden p-6 text-center [backface-visibility:hidden] ${back ? '[transform:rotateY(180deg)]' : ''}`}
      style={{ borderRadius: 'var(--r-card)', ...(back ? { background: 'var(--btn-bg)', color: 'var(--btn-fg)' } : { background: SOFT }) }}
    >
      {row?.image && <img src={row.image} alt="" loading="lazy" className="mb-2 size-16 rounded-full object-cover" />}
      <p className="text-[20px] leading-tight" style={HEAD}>{row?.title}</p>
      {row?.text && <p className="text-[15px] leading-[1.55]">{row.text}</p>}
      {row?.href && back && (
        <a href={liveHref(row.href)} className="mt-1 font-medium underline underline-offset-4">
          {row.title}
        </a>
      )}
    </div>
  )
}

const BOX_HOVER: Record<string, string> = {
  lift: 'transition-[translate,box-shadow] duration-300 hover:-translate-y-1.5 hover:shadow-xl motion-reduce:transition-none',
  border: 'transition-colors hover:border-(--brand)!',
  fill: 'transition-colors hover:bg-(--btn-bg)! hover:text-(--btn-fg)! hover:[&_p]:text-(--btn-fg)! hover:[&_[data-wb-tile]]:bg-white/20! hover:[&_[data-wb-tile]]:text-(--btn-fg)!',
}

function BoxIcon({ icon }: { icon: string | undefined }) {
  if (isIconUrl(icon)) return <img src={icon} alt="" loading="lazy" className="mb-4 size-14 object-contain" />
  const I = ICON_SET[icon ?? '']?.I
  return I ? (
    <span data-wb-tile="" className="mb-4 grid size-14 place-items-center transition-colors" style={{ background: 'color-mix(in srgb, var(--brand) 12%, transparent)', color: 'var(--brand)', borderRadius: 'min(var(--r-card), 16px)' }}>
      <I size={26} strokeWidth={1.7} aria-hidden />
    </span>
  ) : null
}

const perView = (v: number | undefined, d: number) => Math.min(6, Math.max(1, Math.round(num(v, d))))
const seconds = (v: number | undefined) => Math.min(60, Math.max(0, Math.round(num(v))))

/** The tag of a team member's name or a box's title: a heading, so it follows the site's heading style. */
const titleTag = (d: DynSettings) => (d.tag && /^(h[1-6]|p|div)$/.test(d.tag) ? d.tag : 'h3')

export function ContentWidget({ w, d, m, id }: { w: DynWidget; d: DynSettings; m: DynMode; id: string }) {
  const label = useId()
  const rows = d.rows ?? []
  switch (w) {
    case 'dual-heading': {
      const tag = d.tag && /^(h[1-6]|p|div)$/.test(d.tag) ? d.tag : 'h2'
      return (
        <div>
          {createElement(tag, { style: { font: 'inherit', letterSpacing: 'inherit' } }, d.text, d.text && d.accent ? ' ' : '', d.accent && <span key="a" style={{ color: 'var(--brand)' }}>{d.accent}</span>)}
          {d.sub && <p className="mt-3 text-[17px] font-normal leading-[1.6] tracking-normal" style={{ ...MUTED, fontFamily: 'var(--f-body)' }}>{d.sub}</p>}
        </div>
      )
    }
    case 'dual-button':
      return (
        <div className="flex flex-wrap gap-3">
          {rows.slice(0, 2).map((r, i) => (
            <a key={i} href={liveHref(r.href)} className="inline-flex min-h-11 items-center justify-center px-6 py-2.5 text-[15px] font-semibold transition-opacity hover:opacity-80" style={i ? OUTLINE : PRIMARY}>
              {r.title}
            </a>
          ))}
        </div>
      )
    case 'team':
      return (
        <ul className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,180px),1fr))] gap-8">
          {rows.map((r, i) => (
            <li key={i} className="text-center">
              <Photo row={r} className="mx-auto size-28 rounded-full" />
              {createElement(titleTag(d), { className: 'mt-4 text-[18px] leading-tight', style: HEAD }, r.href ? <a href={liveHref(r.href)} className="hover:underline">{r.title}</a> : r.title)}
              {r.text && <p className="mt-1 text-[15px] leading-[1.5]" style={MUTED}>{r.text}</p>}
            </li>
          ))}
        </ul>
      )
    case 'counter': {
      const sep = (d.sep ?? ',').slice(0, 1)
      const v = num(d.value)
      return (
        <div>
          <p className="text-[48px] leading-none tabular-nums" style={HEAD}>
            {d.prefix}
            <span data-wb-count={String(v)} data-wb-count-sep={sep}>{groupNumber(v, sep)}</span>
            {d.accent}
          </p>
          {d.text && <p className="mt-2" style={MUTED}>{d.text}</p>}
        </div>
      )
    }
    case 'circle-progress': {
      const max = Math.max(num(d.max, 100), 1e-6)
      const v = num(d.value)
      const part = Math.min(1, Math.max(0, v / max))
      const C = 2 * Math.PI * 45
      return (
        <div className="inline-flex flex-col items-center gap-3">
          <div className="relative size-36" role="img" aria-label={`${v}${d.accent ?? ''} ${d.text ?? ''}`.trim()}>
            <svg viewBox="0 0 100 100" width="100%" height="100%" fill="none" aria-hidden="true">
              <circle cx="50" cy="50" r="45" stroke="var(--line)" strokeWidth="8" />
              <circle cx="50" cy="50" r="45" stroke="var(--brand)" strokeWidth="8" strokeLinecap="round" strokeDasharray={`${(part * C).toFixed(2)} ${C.toFixed(2)}`} transform="rotate(-90 50 50)" />
            </svg>
            <span className="absolute inset-0 grid place-items-center text-[26px] tabular-nums" style={HEAD}>{`${v}${d.accent ?? ''}`}</span>
          </div>
          {d.text && <p style={MUTED}>{d.text}</p>}
        </div>
      )
    }
    case 'star-rating': {
      const max = Math.min(10, Math.max(1, Math.round(num(d.max, 5))))
      const v = Math.min(max, Math.max(0, num(d.value)))
      const stars = Array.from({ length: max }, (_, i) => <Star key={i} size={20} fill="currentColor" strokeWidth={0} className="shrink-0" aria-hidden />)
      return (
        <div className="inline-flex flex-wrap items-center gap-3">
          <span className="relative inline-flex" role="img" aria-label={`${v} / ${max}`}>
            <span className="flex" style={{ color: 'var(--line)' }}>{stars}</span>
            <span className="absolute inset-y-0 left-0 flex overflow-hidden" style={{ color: '#f5a623', width: `${(v / max) * 100}%` }}>{stars}</span>
          </span>
          {d.text && <span style={MUTED}>{d.text}</span>}
        </div>
      )
    }
    case 'social-share':
      return (
        <div className="flex flex-wrap items-center gap-2">
          {d.text && <span className="mr-1 font-medium">{d.text}</span>}
          {(d.networks ?? []).filter((n) => SHARE[n]).map((n) => (
            <a key={n} data-wb-share={n} aria-label={SHARE[n].name} className="grid size-10 place-items-center rounded-full transition-opacity hover:opacity-70" style={{ background: SOFT }}>
              {SHARE[n].icon}
            </a>
          ))}
        </div>
      )
    case 'before-after': {
      const [a, z] = rows
      const tag = 'absolute top-3 rounded-full bg-black/60 px-3 py-1 text-[12.5px] font-medium text-white'
      const face = 'absolute inset-0 block size-full'
      return (
        <div data-wb-compare="" className="relative touch-pan-y select-none overflow-hidden" style={{ aspectRatio: d.ratio || 1.5, borderRadius: 'var(--r-card)' }}>
          <Photo row={z} className={face} />
          <div data-wb-compare-top="" className="absolute inset-0 [clip-path:inset(0_50%_0_0)]">
            <Photo row={a} className={face} />
            {a?.title && <span className={`${tag} left-3`}>{a.title}</span>}
          </div>
          {z?.title && <span className={`${tag} right-3`}>{z.title}</span>}
          <button type="button" role="slider" data-wb-compare-handle="" aria-label={`${a?.title ?? ''} / ${z?.title ?? ''}`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={50} className="absolute inset-y-0 left-1/2 w-11 -translate-x-1/2 cursor-ew-resize">
            <span className="absolute inset-y-0 left-1/2 w-0.5 -translate-x-1/2 bg-white" />
            <span className="absolute left-1/2 top-1/2 grid size-11 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full bg-white text-black shadow-lg">
              <MoveHorizontal size={18} aria-hidden />
            </span>
          </button>
        </div>
      )
    }
    case 'toc': {
      const level = Math.min(4, Math.max(2, Math.round(num(d.max, 3))))
      return (
        <nav data-wb-toc={String(level)} hidden={m.live || undefined} aria-labelledby={m.live ? undefined : label} className="p-5" style={{ background: SOFT, borderRadius: 'var(--r-card)' }}>
          {d.text && <p id={m.live ? undefined : label} className="mb-3 text-[17px]" style={HEAD}>{d.text}</p>}
          <ol className="space-y-2">{!m.live && <li style={MUTED}>{t('The headings of the page are listed here on the site.')}</li>}</ol>
        </nav>
      )
    }
    case 'flip-box':
      return (
        <div tabIndex={0} className="group outline-offset-4 [perspective:1200px]" style={{ aspectRatio: d.ratio || 1.3 }}>
          <div className="relative size-full transition-transform duration-500 [transform-style:preserve-3d] group-focus-within:[transform:rotateY(180deg)] group-hover:[transform:rotateY(180deg)] group-focus:[transform:rotateY(180deg)] motion-reduce:transition-none">
            <Face row={rows[0]} />
            <Face row={rows[1]} back />
          </div>
        </div>
      )
    case 'data-table': {
      const [head, ...body] = tableRows(d.table)
      if (!head) return null
      const cell = 'px-4 py-3 text-left'
      return (
        <div className="overflow-x-auto" tabIndex={0} style={{ border: '1px solid var(--line)', borderRadius: 'var(--r-card)' }}>
          <table className="w-full border-collapse text-[15px]">
            {d.text && <caption className="px-4 pt-3 text-left font-medium">{d.text}</caption>}
            <thead style={{ background: SOFT }}>
              <tr>{head.map((c, i) => <th key={i} className={`${cell} font-semibold`}>{c}</th>)}</tr>
            </thead>
            <tbody>
              {body.map((r, y) => (
                <tr key={y} style={{ borderTop: '1px solid var(--line)' }}>{head.map((_, i) => <td key={i} className={cell}>{r[i] ?? ''}</td>)}</tr>
              ))}
            </tbody>
          </table>
        </div>
      )
    }
    case 'icon-box': {
      const r = rows[0] ?? {}
      const cls = `block h-full p-7 ${BOX_HOVER[d.hover ?? 'none'] ?? ''}`
      const style: CSSProperties = { border: '1px solid var(--line)', borderRadius: 'var(--r-card)', background: 'var(--card)' }
      const body = (
        <>
          <BoxIcon icon={d.icon} />
          {createElement(titleTag(d), { className: 'text-[20px] leading-tight', style: HEAD }, r.title)}
          {r.text && <p className="mt-2 text-[15.5px] leading-[1.6] text-(--muted)">{r.text}</p>}
        </>
      )
      return r.href ? <a href={liveHref(r.href)} className={cls} style={style}>{body}</a> : <div className={cls} style={style}>{body}</div>
    }
    case 'toggle':
      return (
        <div className="space-y-3">
          {rows.map((r, i) => (
            <details key={i} className="group/tg px-5" style={{ border: '1px solid var(--line)', borderRadius: 'min(var(--r-card), 16px)' }}>
              <summary className="flex min-h-14 cursor-pointer list-none items-center justify-between gap-4 py-3 text-[16.5px] [&::-webkit-details-marker]:hidden" style={HEAD}>
                {r.title}
                <ChevronDown size={18} aria-hidden className="shrink-0 transition-transform group-open/tg:rotate-180 motion-reduce:transition-none" />
              </summary>
              <p className="whitespace-pre-line pb-5 text-[15.5px] leading-[1.65]" style={MUTED}>{r.text}</p>
            </details>
          ))}
        </div>
      )
    case 'logo-carousel': {
      const n = perView(d.columns, 5)
      return (
        <Strip id={id} live={!!m.live} auto={seconds(d.autoplay)} track={{ style: stripStyle({ m: Math.min(2, n), t: Math.min(3, n), d: n }, 24), className: 'items-center' }}>
          {rows.map((r, i) => {
            const logo = r.image ? <img src={r.image} alt={r.title ?? ''} loading="lazy" className="mx-auto h-12 w-full object-contain" /> : <span className="grid h-12 place-items-center text-[18px]" style={{ ...HEAD, ...MUTED }}>{r.title}</span>
            return <div key={i} className="px-2 py-1">{r.href ? <a href={liveHref(r.href)} className="block transition-opacity hover:opacity-70">{logo}</a> : logo}</div>
          })}
        </Strip>
      )
    }
    case 'content-carousel': {
      const n = perView(d.columns, 3)
      return (
        <Strip id={id} live={!!m.live} auto={seconds(d.autoplay)} track={{ style: stripStyle({ m: 1, t: Math.min(2, n), d: n }, 24) }}>
          {rows.map((r, i) => (
            <div key={i} className="min-w-0 overflow-hidden" style={{ border: '1px solid var(--line)', borderRadius: 'var(--r-card)', background: 'var(--card)' }}>
              {r.image && <img src={r.image} alt="" loading="lazy" className="aspect-[3/2] w-full object-cover" />}
              <div className="p-6">
                {createElement(titleTag(d), { className: 'text-[19px] leading-tight', style: HEAD }, r.href ? <a href={liveHref(r.href)} className="hover:underline">{r.title}</a> : r.title)}
                {r.text && <p className="mt-2 text-[15.5px] leading-[1.6]" style={MUTED}>{r.text}</p>}
              </div>
            </div>
          ))}
        </Strip>
      )
    }
    default:
      return null
  }
}
