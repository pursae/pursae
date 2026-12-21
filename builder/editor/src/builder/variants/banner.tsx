import { useState, type CSSProperties } from 'react'
import { ArrowRight, ArrowUpRight, ChevronRight, Cookie, Megaphone, Sparkles, X } from 'lucide-react'
import { useB } from '../store'
import { useLive } from '../live/ctx'
import type { Section } from '../types'
import { Btn, E, Social, W, cn, secPad } from './kit'
import type { KindVariants } from './types'
import { t } from '../i18n'

/* ---------- Shared bits ---------- */
function Text({ s, el = 'text', className, style }: { s: Section; el?: string; className?: string; style?: CSSProperties }) {
  return <E s={s} el={el} kind="text" className={className} style={style} />
}

function Link({ s, className, style }: { s: Section; className?: string; style?: CSSProperties }) {
  return <E s={s} el="link" kind="link" as="a" hint="a" className={className} style={style} />
}

/** Link with a trailing arrow (hidden with the link when it's empty in preview). */
function ArrowLink({ s, className, style, icon = 'arrow' }: { s: Section; className?: string; style?: CSSProperties; icon?: 'arrow' | 'up' | 'chevron' }) {
  const { preview } = useB()
  if (preview && !s.content.link) return null
  const Icon = icon === 'up' ? ArrowUpRight : icon === 'chevron' ? ChevronRight : ArrowRight
  return (
    <span className={cn('group inline-flex items-center gap-1.5 whitespace-nowrap font-semibold', className)} style={style}>
      <Link s={s} />
      <Icon size={15} aria-hidden className="transition-transform duration-300 group-hover:translate-x-0.5" />
    </span>
  )
}

const Spark = ({ className, style }: { className?: string; style?: CSSProperties }) => (
  <svg aria-hidden viewBox="0 0 24 24" className={className} style={style}>
    <path d="M12 0c.8 6.2 5 10.9 12 12-7 1.1-11.2 5.8-12 12-.8-6.2-5-10.9-12-12C7 10.9 11.2 6.2 12 0z" fill="currentColor" />
  </svg>
)

/* ---------- Designs ---------- */
function BannerBrand({ s }: { s: Section }) {
  return (
    <div className="py-3">
      <W className="flex flex-wrap items-center justify-center gap-x-3 gap-y-1 text-center text-[14px] font-medium">
        <Text s={s} />
        <ArrowLink s={s} className="underline decoration-1 underline-offset-4" style={{ color: 'var(--accent)' }} />
      </W>
    </div>
  )
}

function BannerPill({ s }: { s: Section }) {
  return (
    <div className="py-2.5">
      <W className="flex flex-wrap items-center justify-center gap-x-3 gap-y-1.5 text-center text-[14px]">
        <E s={s} el="badge" kind="badge" className="inline-flex h-6 items-center rounded-full px-2.5 text-[11.5px] font-bold uppercase tracking-[.08em]" style={{ background: 'var(--btn-bg)', color: 'var(--btn-fg)' }} />
        <Text s={s} style={{ color: 'var(--muted)' }} />
        <ArrowLink s={s} icon="chevron" style={{ color: 'var(--fg)' }} />
      </W>
    </div>
  )
}

function BannerGradient({ s }: { s: Section }) {
  return (
    <div
      className="relative overflow-hidden py-3"
      style={{
        color: 'var(--btn-fg)',
        backgroundColor: 'var(--btn-bg)',
        backgroundImage: 'radial-gradient(60% 180% at 12% 0%, rgba(255,255,255,.22), transparent 60%), linear-gradient(100deg, var(--btn-bg), oklch(from var(--btn-bg) calc(l * .92) calc(c * 1.1) calc(h + 55)) 55%, oklch(from var(--btn-bg) l c calc(h + 110)))',
      }}
    >
      <W className="relative flex flex-wrap items-center justify-center gap-x-4 gap-y-1.5 text-center text-[14px] font-medium">
        <Sparkles size={16} aria-hidden className="shrink-0 opacity-90" />
        <Text s={s} />
        <span className="inline-flex items-center rounded-full px-3 py-1" style={{ background: 'color-mix(in srgb, var(--btn-fg) 16%, transparent)', boxShadow: 'inset 0 0 0 1px color-mix(in srgb, var(--btn-fg) 28%, transparent)' }}>
          <ArrowLink s={s} className="text-[13px]" />
        </span>
      </W>
    </div>
  )
}

function BannerTicker({ s }: { s: Section }) {
  const sep = (n: number) =>
    Array.from({ length: n }, (_, i) => (
      <Spark key={i} className="size-2.5 shrink-0" style={{ opacity: 0.25 + (i / n) * 0.55 }} />
    ))
  return (
    <div className="overflow-hidden" style={{ background: 'var(--fg)', color: 'var(--bg)' }}>
      <div className="flex items-center justify-center gap-5 py-3 font-mono text-[12.5px] font-medium uppercase tracking-[.12em] @3xl:gap-7">
        <div aria-hidden className="hidden shrink-0 items-center gap-7 @3xl:flex" style={{ maskImage: 'linear-gradient(90deg, transparent, #000)' }}>
          {sep(5)}
        </div>
        <div className="flex min-w-0 flex-wrap items-center justify-center gap-x-5 gap-y-1 px-6 text-center @3xl:flex-nowrap @3xl:px-0">
          <Text s={s} className="@3xl:whitespace-nowrap" />
          <Spark className="hidden size-2.5 shrink-0 @md:block" />
          <ArrowLink s={s} className="underline decoration-1 underline-offset-4" />
        </div>
        <div aria-hidden className="hidden shrink-0 flex-row-reverse items-center gap-7 @3xl:flex" style={{ maskImage: 'linear-gradient(270deg, transparent, #000)' }}>
          {sep(5)}
        </div>
      </div>
    </div>
  )
}

function BannerCountdown({ s }: { s: Section }) {
  return (
    <div className="py-3">
      <W className="flex flex-wrap items-center justify-center gap-x-5 gap-y-2.5 text-[14px]">
        <Text s={s} className="text-center font-medium" />
        <span className="inline-flex items-center gap-2">
          <span aria-hidden className="relative flex size-2">
            <span className="absolute inset-0 motion-safe:animate-ping rounded-full opacity-60" style={{ background: 'var(--accent)' }} />
            <span className="relative size-2 rounded-full" style={{ background: 'var(--accent)' }} />
          </span>
          <E s={s} el="countdown" kind="text" className="rounded-[min(var(--r-btn),8px)] px-2.5 py-1 font-mono text-[14px] font-semibold tabular-nums tracking-[.04em]" style={{ background: 'var(--fg)', color: 'var(--bg)' }} />
        </span>
        <Btn s={s} el="link" size="sm" className="h-8 px-3.5 text-[13px]" />
      </W>
    </div>
  )
}

function BannerCookie({ s }: { s: Section }) {
  return (
    <div className="py-4">
      <W>
        <div className="flex flex-col gap-4 p-4 @3xl:flex-row @3xl:items-center @3xl:gap-5 @3xl:py-3.5 @3xl:pl-4 @3xl:pr-3.5" style={{ background: 'linear-gradient(var(--card), var(--card)), var(--bg)', border: '1px solid var(--line)', borderRadius: 'min(var(--r-card), 18px)', boxShadow: '0 18px 40px -24px rgba(0,0,0,.3)' }}>
          <div className="flex min-w-0 flex-1 items-start gap-3.5 @3xl:items-center">
            <span aria-hidden className="grid size-10 shrink-0 place-items-center" style={{ borderRadius: 'min(var(--r-card), 12px)', background: 'color-mix(in srgb, var(--accent) 14%, transparent)', color: 'var(--accent)' }}>
              <Cookie size={19} strokeWidth={1.8} />
            </span>
            <Text s={s} className="text-[14px] leading-[1.5]" style={{ color: 'var(--muted)' }} />
          </div>
          <Btn s={s} el="link" size="sm" className="shrink-0 self-start @3xl:self-auto" />
        </div>
      </W>
    </div>
  )
}

function BannerFloat({ s }: { s: Section }) {
  return (
    <div className="px-4 py-4">
      <div className="mx-auto flex w-fit max-w-full flex-wrap items-center justify-center gap-x-3 gap-y-1 py-2 pl-2 pr-4 text-center text-[13.5px]" style={{ background: 'linear-gradient(var(--card), var(--card)), var(--bg)', borderRadius: 999, border: '1px solid var(--line)', boxShadow: '0 12px 30px -16px rgba(0,0,0,.28)' }}>
        <span aria-hidden className="grid size-6 shrink-0 place-items-center rounded-full" style={{ background: 'color-mix(in srgb, var(--accent) 14%, transparent)' }}>
          <span className="size-2 rounded-full" style={{ background: 'var(--accent)', boxShadow: '0 0 0 3px color-mix(in srgb, var(--accent) 22%, transparent)' }} />
        </span>
        <Text s={s} className="font-medium" />
        <span aria-hidden className="hidden h-4 w-px @md:block" style={{ background: 'var(--line)' }} />
        <ArrowLink s={s} style={{ color: 'var(--accent)' }} />
      </div>
    </div>
  )
}

function BannerIcon({ s }: { s: Section }) {
  return (
    <div className="border-b py-3" style={{ borderColor: 'var(--line)' }}>
      <W className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 text-[14px]">
        <div className="flex min-w-0 items-center gap-3">
          <span aria-hidden className="grid size-8 shrink-0 place-items-center rounded-full" style={{ background: 'var(--btn-bg)', color: 'var(--btn-fg)' }}>
            <Megaphone size={15} strokeWidth={2} />
          </span>
          <Text s={s} className="font-medium" />
        </div>
        <ArrowLink s={s} icon="up" className="pl-11 @3xl:pl-0" style={{ color: 'var(--accent)' }} />
      </W>
    </div>
  )
}

function BannerSplit({ s }: { s: Section }) {
  return (
    <div className="py-2.5">
      <W className="grid items-center gap-x-6 gap-y-1.5 text-center text-[13.5px] @3xl:grid-cols-[1fr_auto_1fr] @3xl:text-left">
        <Text s={s} className="font-medium" />
        <span aria-hidden className="mx-auto hidden h-4 w-px @3xl:block" style={{ background: 'var(--line)' }} />
        <div className="flex flex-wrap items-center justify-center gap-x-3 gap-y-1 @3xl:justify-end">
          <Text s={s} el="text2" style={{ color: 'var(--muted)' }} />
          <ArrowLink s={s} style={{ color: 'var(--accent)' }} />
        </div>
      </W>
    </div>
  )
}

function BannerDismiss({ s }: { s: Section }) {
  const { preview } = useB()
  const live = useLive()
  const [closed, setClosed] = useState(false)
  if (preview && closed) return null
  return (
    <div className="relative border-t-2 py-3" data-wb-dismiss={live ? s.id : undefined} style={{ borderColor: 'var(--accent)' }}>
      <W className="flex items-center gap-4">
        <span aria-hidden className="hidden w-8 shrink-0 @3xl:block" />
        <p className="flex min-w-0 flex-1 flex-wrap items-center justify-center gap-x-2 gap-y-1 text-center text-[14px]">
          <Text s={s} />
          <ArrowLink s={s} className="underline decoration-1 underline-offset-4" style={{ color: 'var(--accent)' }} />
        </p>
        <button
          type="button"
          aria-label="Close the announcement"
          data-wb-dismiss-btn={live ? '' : undefined}
          onClick={(e) => {
            e.stopPropagation()
            if (preview) setClosed(true)
          }}
          className="grid size-8 shrink-0 place-items-center rounded-full transition-colors hover:bg-[color-mix(in_srgb,var(--fg)_9%,transparent)]"
          style={{ color: 'var(--muted)' }}
        >
          <X size={16} aria-hidden />
        </button>
      </W>
    </div>
  )
}

function BannerSparkle({ s }: { s: Section }) {
  return (
    <div className="relative overflow-hidden py-3.5">
      <Spark className="absolute left-[8%] top-1.5 hidden size-3 @3xl:block" style={{ color: 'var(--accent)', opacity: 0.5 }} />
      <Spark className="absolute bottom-1.5 left-[14%] hidden size-2 @3xl:block" style={{ color: 'var(--accent)', opacity: 0.35 }} />
      <Spark className="absolute right-[10%] top-2 hidden size-2.5 @3xl:block" style={{ color: 'var(--accent)', opacity: 0.45 }} />
      <Spark className="absolute bottom-2 right-[16%] hidden size-3.5 @3xl:block" style={{ color: 'var(--accent)', opacity: 0.3 }} />
      <W className="relative flex flex-wrap items-center justify-center gap-x-3 gap-y-1.5 text-center text-[14.5px]">
        <Spark className="size-4 shrink-0" style={{ color: 'var(--accent)' }} />
        <Text s={s} className="font-medium" />
        <span className="inline-flex items-center rounded-[min(var(--r-btn),6px)] px-2 py-0.5" style={{ background: 'color-mix(in srgb, var(--accent) 18%, transparent)' }}>
          <ArrowLink s={s} style={{ color: 'var(--fg)' }} />
        </span>
      </W>
    </div>
  )
}

/** A row of social network icons with a short line (patch 0034). */
function BannerSocial({ s }: { s: Section }) {
  return (
    <div className="py-4">
      <W className="flex flex-wrap items-center justify-center gap-x-5 gap-y-3 text-center text-[14.5px] font-medium">
        <Text s={s} />
        <Social s={s} tile="round" size={18} />
      </W>
    </div>
  )
}

/* ---------- Spacer and divider line (patch 0037) ---------- */
/**
 * Empty room between sections: its height is the section's spacing setting. Nothing shows on the
 * site; the editor draws a dashed box so it can be clicked, moved and removed.
 */
function BannerSpacer({ s }: { s: Section }) {
  const live = useLive()
  return (
    <div style={secPad(s)} aria-hidden={live ? true : undefined}>
      {!live && (
        <div className="mx-6 grid h-8 place-items-center rounded-md border border-dashed text-[12px] font-medium" style={{ borderColor: 'var(--line)', color: 'var(--muted)' }}>
          {t('Space')}
        </div>
      )}
    </div>
  )
}

/** A thin line across the content width, with the section's spacing above and below. */
function BannerLine({ s }: { s: Section }) {
  return (
    <div style={secPad(s)}>
      <W>
        <hr className="m-0 border-0 border-t" style={{ borderColor: 'var(--line)' }} />
      </W>
    </div>
  )
}

export const BANNER: KindVariants = {
  kind: 'banner',
  fields: [
    { key: 'badge', label: t('Badge'), el: 'badge', def: t('New') },
    { key: 'countdown', label: t('Countdown'), el: 'text', def: '02 : 14 : 37', hint: t('Static text; e.g. 02 : 14 : 37') },
    { key: 'social', label: t('Social accounts'), el: 'text', def: 'instagram, facebook, x, youtube', hint: t('Separate with commas; for a URL write name|https://….') },
    { key: 'text2', label: t('Second message'), el: 'text', def: t('Free migration support all through November.') },
  ],
  variants: [
    { id: 'default', name: t('Thin strip'), tags: ['Minimal'], blurb: t('A centered one-line announcement.') },
    { id: 'brand-arrow', name: t('Brand strip'), tags: ['Modern', 'Daring'], blurb: t('A brand-colored strip with an arrow link.'), C: BannerBrand, style: { palette: 'brand' } },
    { id: 'new-pill', name: t('With a "New" badge'), tags: ['Dark', 'SaaS'], blurb: t('An announcement on a dark background with a "New" badge.'), C: BannerPill, style: { palette: 'dark' }, extras: ['badge'] },
    { id: 'gradient', name: t('Gradient strip'), tags: ['Gradient', 'Daring'], blurb: t('A strip with a colorful gradient derived from the brand color.'), C: BannerGradient },
    { id: 'ticker', name: t('Marquee look'), tags: ['Daring', 'Agency'], blurb: t('A big, uppercase, inverted band with star separators.'), C: BannerTicker },
    { id: 'countdown', name: t('Countdown'), tags: ['E-commerce', 'Daring'], blurb: t('A counter and a small button for a campaign.'), C: BannerCountdown, style: { palette: 'light' }, extras: ['countdown'] },
    { id: 'notice', name: t('Info card'), tags: ['Minimal', 'Corporate'], blurb: t('A note and a confirm button in a card with an icon.'), C: BannerCookie },
    { id: 'floating-pill', name: t('Floating capsule'), tags: ['Modern', 'Glass'], blurb: t('A small centered capsule on the page background.'), C: BannerFloat, style: { bg: 'transparent' } },
    { id: 'icon-left', name: t('Row with icon'), tags: ['Corporate', 'Minimal'], blurb: t('Icon and text on the left, link on the right.'), C: BannerIcon, style: { palette: 'light' } },
    { id: 'split', name: t('Two messages'), tags: ['E-commerce', 'Modern'], blurb: t('Two separate announcements split by a divider.'), C: BannerSplit, extras: ['text2'] },
    { id: 'dismiss', name: t('Dismissible'), tags: ['Minimal', 'SaaS'], blurb: t('A strip with a colored top line and a close button.'), C: BannerDismiss },
    { id: 'sparkle', name: t('Sparkle highlight'), tags: ['Modern', 'Gradient'], blurb: t('Star decorations and a highlighter-style link.'), C: BannerSparkle, style: { palette: 'sand' } },
    { id: 'spacer', name: t('Empty space'), tags: ['Minimal'], blurb: t('Room between two sections; its height is the spacing setting. Invisible on the site.'), C: BannerSpacer, hide: ['text', 'link'], style: { bg: 'transparent' }, box: { padding: { t: 32, r: 0, b: 32, l: 0 } } },
    { id: 'line', name: t('Divider line'), tags: ['Minimal'], blurb: t('A thin line between two sections.'), C: BannerLine, hide: ['text', 'link'], style: { bg: 'transparent' }, box: { padding: { t: 24, r: 0, b: 24, l: 0 } } },
    { id: 'social', name: t('Social icons'), tags: ['Minimal', 'Modern'], blurb: t('A short line and your social network icons.'), C: BannerSocial, extras: ['social'], hide: ['link'] },
  ],
}
