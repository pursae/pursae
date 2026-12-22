import type { CSSProperties, ReactNode } from 'react'
import { ArrowRight, ArrowUpRight, Check, ChevronLeft, ChevronRight, Plus } from 'lucide-react'
import { IMAGES, SHADOWS, getGrid } from '../data'
import type { GridSettings, Section } from '../types'
import { Btn, E, ECard, EIcon, EImage, GRID_CLS, W, cardStyle, cn, gridStyle, secPad, useType } from './kit'
import type { KindVariants } from './types'
import { t } from '../i18n'
import { useLive } from '../live/ctx'
import { PHOTOS } from './photos'

/* ---------- Shared pieces ---------- */
const isCenter = (s: Section) => s.style.align === 'center'
const num = (n: number) => String(n + 1).padStart(2, '0')
const mix = (v: string, p: number) => `color-mix(in srgb, var(${v}) ${p}%, transparent)`
const radius = (g: GridSettings) => (g.radius !== undefined ? `${g.radius}px` : 'var(--r-card)')

function Eyebrow({ s, look = 'text', className }: { s: Section; look?: 'text' | 'pill'; className?: string }) {
  if (look === 'pill')
    return (
      <E
        s={s}
        el="eyebrow"
        kind="badge"
        className={cn('inline-flex items-center rounded-full px-3 py-1 text-[12.5px] font-semibold tracking-[.02em]', className)}
        style={{ color: 'var(--accent)', background: mix('--accent', 12), boxShadow: `inset 0 0 0 1px ${mix('--accent', 26)}` }}
      />
    )
  return <E s={s} el="eyebrow" kind="badge" className={cn('inline-block text-[12.5px] font-semibold uppercase tracking-[.14em]', className)} style={{ color: 'var(--accent)' }} />
}

/** Eyebrow + h2 + body; `split` puts the body beside the title on wide pages (left-aligned sections only). */
function Head({ s, eyebrow, scale = 1, split, center = isCenter(s), className, children }: { s: Section; eyebrow?: 'text' | 'pill'; scale?: number; split?: boolean; center?: boolean; className?: string; children?: ReactNode }) {
  const { title, body } = useType(s)
  const t = <E s={s} el="title" kind="heading" as="h2" hint="h2" className="mt-4 block text-balance" style={title(s.style.titleSize * scale, 30)} />
  const b = s.content.body !== undefined && <E s={s} el="body" kind="text" as="p" hint="p" multiline className={cn('block text-[17px] leading-[1.65]', !split && 'mt-5')} style={body} />
  if (split && !center)
    return (
      <div className={cn('grid gap-6 @4xl:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)] @4xl:items-end @4xl:gap-16', className)}>
        <div>
          <Eyebrow s={s} look={eyebrow} />
          {t}
        </div>
        <div className="@4xl:pb-2">
          {b}
          {children}
        </div>
      </div>
    )
  return (
    <div className={cn('max-w-2xl', center && 'mx-auto text-center', className)}>
      <Eyebrow s={s} look={eyebrow} />
      {t}
      {b}
      {children}
    </div>
  )
}

function ITitle({ s, id, size = 18, plain, className, style }: { s: Section; id: string; size?: number; plain?: boolean; className?: string; style?: CSSProperties }) {
  const { head } = useType(s)
  return (
    <E
      s={s}
      el={`items.${id}.title`}
      kind="heading"
      as="h3"
      hint="h3"
      className={cn('block text-balance', plain && 'font-semibold tracking-[-0.01em]', className)}
      style={{ ...(plain ? { fontSize: size, lineHeight: 1.3 } : head(size)), ...style }}
    />
  )
}

const IText = ({ s, id, className, style }: { s: Section; id: string; className?: string; style?: CSSProperties }) => (
  <E s={s} el={`items.${id}.text`} kind="text" as="p" hint="p" multiline className={cn('block text-[14.5px] leading-[1.6]', className)} style={{ color: 'var(--muted)', ...style }} />
)

const Icon = ({ s, id, className }: { s: Section; id: string; className?: string }) => <EIcon s={s} el={`items.${id}.icon`} className={className} />

function MoreLink({ s, className }: { s: Section; className?: string }) {
  if (s.content.primary === undefined) return null
  return (
    <div className={cn('group flex items-center gap-2 text-[15px] font-semibold', className)} style={{ color: 'var(--accent)' }}>
      <E s={s} el="primary" kind="link" as="a" hint="a" />
      <ArrowRight size={17} aria-hidden className="transition-transform duration-300 group-hover:translate-x-1" />
    </div>
  )
}

/** Clipped layer for card decorations (keeps the card itself unclipped so its editor label shows). */
const Deco = ({ children, className }: { children: ReactNode; className?: string }) => (
  <div aria-hidden className={cn('pointer-events-none absolute inset-0 overflow-hidden', className)} style={{ borderRadius: 'inherit' }}>
    {children}
  </div>
)

/* ---------- Bento ---------- */
const BENTO_SPAN = ['@3xl:col-span-2', '', '', '@3xl:col-span-2', '@5xl:col-span-2', '']
const BENTO_WIDE = ['@3xl:max-w-[52%]', '', '', '@3xl:max-w-[52%]', '@5xl:max-w-[52%]', '']

function BentoArt({ k }: { k: number }) {
  if (k === 0)
    return (
      <div className="absolute inset-y-0 right-0 hidden w-[44%] items-end gap-2 px-8 pt-16 @3xl:flex">
        {[34, 52, 41, 68, 57, 84, 100].map((h, j) => (
          <span key={j} className="flex-1 rounded-t-[min(var(--r-card),8px)]" style={{ height: `${h * 0.78}%`, background: `linear-gradient(180deg, ${mix('--accent', 26 + j * 10)}, ${mix('--accent', 3)})` }} />
        ))}
      </div>
    )
  if (k === 3)
    return (
      <div
        className="absolute inset-y-0 right-0 hidden w-1/2 @3xl:block"
        style={{
          backgroundImage: `radial-gradient(${mix('--fg', 24)} 1.2px, transparent 1.7px)`,
          backgroundSize: '18px 18px',
          maskImage: 'radial-gradient(70% 70% at 60% 50%, #000 30%, transparent)',
          WebkitMaskImage: 'radial-gradient(70% 70% at 60% 50%, #000 30%, transparent)',
        }}
      >
        <span className="absolute left-[46%] top-[38%] size-3 rounded-full" style={{ background: 'var(--accent)', boxShadow: `0 0 0 7px ${mix('--accent', 18)}, 0 0 36px var(--accent)` }} />
        <span className="absolute left-[72%] top-[64%] size-2 rounded-full" style={{ background: 'var(--accent)', opacity: 0.6 }} />
        <span className="absolute left-[28%] top-[70%] size-1.5 rounded-full" style={{ background: 'var(--accent)', opacity: 0.45 }} />
      </div>
    )
  if (k === 4)
    return (
      <div className="absolute -right-20 top-1/2 hidden size-[360px] -translate-y-1/2 @5xl:block">
        {[1, 0.76, 0.52, 0.3].map((r, j) => (
          <span key={j} className="absolute rounded-full" style={{ inset: `${(1 - r) * 50}%`, border: `1px solid ${mix('--accent', 16 + j * 12)}` }} />
        ))}
        <span className="absolute inset-[45%] rounded-full" style={{ background: 'var(--accent)', boxShadow: '0 0 48px var(--accent)' }} />
      </div>
    )
  return <span className="absolute -right-12 -top-12 size-44 rounded-full blur-2xl" style={{ background: mix('--accent', 16) }} />
}

function FeaturesBento({ s }: { s: Section }) {
  const g = getGrid(s)
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} split />
        <div data-grid={s.id} className="mt-14 grid grid-flow-row-dense grid-cols-1 @3xl:grid-cols-2 @5xl:grid-cols-3" style={{ columnGap: g.gapX, rowGap: g.gapY }}>
          {s.items.map((i, n) => {
            const k = n % 6
            return (
              <ECard key={i.id} s={s} id={i.id} className={cn('relative flex min-h-[260px] flex-col', BENTO_SPAN[k])} style={cardStyle(g)}>
                <Deco>
                  <BentoArt k={k} />
                </Deco>
                <Icon s={s} id={i.id} className="relative" />
                <div className={cn('relative mt-auto pt-12', BENTO_WIDE[k])}>
                  <ITitle s={s} id={i.id} size={BENTO_SPAN[k] ? 23 : 19} />
                  <IText s={s} id={i.id} className="mt-2" />
                </div>
              </ECard>
            )
          })}
        </div>
      </W>
    </div>
  )
}

/* ---------- Icon list, two columns ---------- */
function FeaturesIconList({ s }: { s: Section }) {
  const g = getGrid(s)
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} split />
        <ul data-grid={s.id} className="mt-14 grid grid-cols-1 @3xl:grid-cols-2" style={{ columnGap: g.gapX, rowGap: g.gapY }}>
          {s.items.map((i) => (
            <ECard key={i.id} as="li" s={s} id={i.id} className="flex gap-5 py-7" style={{ borderTop: '1px solid var(--line)' }}>
              <Icon s={s} id={i.id} />
              <div className="min-w-0 pt-1">
                <ITitle s={s} id={i.id} size={17} plain />
                <IText s={s} id={i.id} className="mt-1.5" />
              </div>
            </ECard>
          ))}
        </ul>
      </W>
    </div>
  )
}

/* ---------- Alternating big numbers ---------- */
function FeaturesNumbers({ s }: { s: Section }) {
  const g = getGrid(s)
  const { fp } = useType(s)
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} split />
        <ol data-grid={s.id} className="mt-14 grid" style={{ rowGap: g.gapY }}>
          {s.items.map((i, n) => (
            <ECard key={i.id} as="li" s={s} id={i.id} className="grid items-center gap-6 py-10 @4xl:grid-cols-2 @4xl:gap-16 @4xl:py-12" style={{ borderTop: '1px solid var(--line)' }}>
              <div
                aria-hidden
                className={cn('select-none leading-[.82] tabular-nums', n % 2 === 1 && '@4xl:order-last @4xl:text-right')}
                style={{
                  fontFamily: fp.display,
                  fontWeight: fp.weight,
                  fontSize: 'clamp(84px, 15cqi, 176px)',
                  letterSpacing: '-0.05em',
                  color: 'transparent',
                  backgroundImage: `linear-gradient(180deg, var(--accent) 10%, ${mix('--accent', 4)} 92%)`,
                  WebkitBackgroundClip: 'text',
                  backgroundClip: 'text',
                }}
              >
                {num(n)}
              </div>
              <div className={cn('max-w-lg', n % 2 === 0 && '@4xl:justify-self-end')}>
                <div className="flex items-center gap-4">
                  <Icon s={s} id={i.id} />
                  <ITitle s={s} id={i.id} size={27} />
                </div>
                <IText s={s} id={i.id} className="mt-4 text-[16.5px] leading-[1.65]" />
              </div>
            </ECard>
          ))}
        </ol>
      </W>
    </div>
  )
}

/* ---------- Sticky heading + cards ---------- */
function FeaturesSticky({ s }: { s: Section }) {
  const g = getGrid(s)
  return (
    <div style={secPad(s)}>
      <W className="grid gap-12 @4xl:grid-cols-[minmax(0,.85fr)_minmax(0,1.15fr)] @4xl:gap-16">
        <div className="@4xl:sticky @4xl:top-24 @4xl:self-start">
          <Head s={s} scale={0.82} center={false} />
          <MoreLink s={s} className="mt-8" />
        </div>
        <div data-grid={s.id} className="grid grid-cols-1 @2xl:grid-cols-2" style={{ columnGap: g.gapX, rowGap: g.gapY }}>
          {s.items.map((i, n) => (
            <ECard key={i.id} s={s} id={i.id} className={cn('flex flex-col', n % 2 === 1 && '@4xl:translate-y-8')} style={cardStyle(g)}>
              <div className="flex items-start justify-between gap-4">
                <Icon s={s} id={i.id} />
                <span aria-hidden className="font-mono text-[12px] tracking-wider" style={{ color: 'var(--muted)' }}>
                  {num(n)}
                </span>
              </div>
              <ITitle s={s} id={i.id} size={19} className="mt-10" />
              <IText s={s} id={i.id} className="mt-2" />
            </ECard>
          ))}
        </div>
      </W>
    </div>
  )
}

/* ---------- Dark glass cards ---------- */
function FeaturesGlass({ s }: { s: Section }) {
  const g = getGrid(s)
  const c = isCenter(s)
  const grid = `linear-gradient(${mix('--fg', 6)} 1px, transparent 1px), linear-gradient(90deg, ${mix('--fg', 6)} 1px, transparent 1px)`
  return (
    <div className="relative isolate overflow-hidden" style={secPad(s)}>
      <div aria-hidden className="pointer-events-none absolute inset-0 -z-10">
        <div className="absolute left-1/2 top-0 h-[560px] w-[960px] max-w-[150%] -translate-x-1/2 -translate-y-[38%] rounded-full blur-3xl" style={{ background: `radial-gradient(closest-side, ${mix('--accent', 40)}, transparent)` }} />
        <div className="absolute -bottom-48 -right-32 size-[520px] rounded-full blur-3xl" style={{ background: `radial-gradient(closest-side, ${mix('--btn-bg', 26)}, transparent)` }} />
        <div className="absolute inset-0" style={{ backgroundImage: grid, backgroundSize: '56px 56px', maskImage: 'radial-gradient(60% 55% at 50% 0%, #000, transparent)', WebkitMaskImage: 'radial-gradient(60% 55% at 50% 0%, #000, transparent)' }} />
      </div>
      <W>
        <Head s={s} eyebrow="pill" />
        <div data-grid={s.id} className={cn(GRID_CLS, 'mt-14')} style={gridStyle(g)}>
          {s.items.map((i) => (
            <ECard
              key={i.id}
              s={s}
              id={i.id}
              className={cn('relative flex flex-col', c && 'items-center text-center')}
              style={{
                padding: g.pad,
                background: g.bg ?? mix('--fg', 4),
                border: `1px solid ${g.borderColor ?? mix('--fg', 11)}`,
                borderRadius: radius(g),
                backdropFilter: 'blur(14px)',
                WebkitBackdropFilter: 'blur(14px)',
                boxShadow: `inset 0 1px 0 ${mix('--fg', 8)}, 0 24px 60px -32px rgba(0,0,0,.6)`,
              }}
            >
              <span aria-hidden className="pointer-events-none absolute inset-x-8 top-0 h-px" style={{ background: `linear-gradient(90deg, transparent, ${mix('--accent', 85)}, transparent)` }} />
              <Icon s={s} id={i.id} className="mb-7" />
              <ITitle s={s} id={i.id} size={18} plain />
              <IText s={s} id={i.id} className="mt-2" />
            </ECard>
          ))}
        </div>
      </W>
    </div>
  )
}

/* ---------- Gradient border cards ---------- */
function FeaturesGradientBorder({ s }: { s: Section }) {
  const g = getGrid(s)
  const c = isCenter(s)
  const r = radius(g)
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} split />
        <div data-grid={s.id} className={cn(GRID_CLS, 'mt-14')} style={gridStyle(g)}>
          {s.items.map((i, n) => (
            <ECard
              key={i.id}
              s={s}
              id={i.id}
              className="group relative"
              style={{
                padding: 1,
                borderRadius: r,
                background: `linear-gradient(${140 + n * 37}deg, ${mix('--accent', 80)}, var(--line) 36%, var(--line) 64%, ${mix('--accent', 40)})`,
                boxShadow: g.shadow !== 'none' ? SHADOWS[g.shadow] : `0 18px 40px -28px ${mix('--accent', 55)}`,
              }}
            >
              <div
                className={cn('relative flex h-full flex-col overflow-hidden', c && 'items-center text-center')}
                style={{ padding: g.pad, borderRadius: `max(0px, calc(${r} - 1px))`, background: g.bg ? g.bg : 'linear-gradient(var(--card), var(--card)), var(--bg)' }}
              >
                <span aria-hidden className="pointer-events-none absolute -left-16 -top-16 size-48 rounded-full blur-2xl transition-opacity duration-500 group-hover:opacity-100" style={{ background: mix('--accent', 16), opacity: 0.7 }} />
                <Icon s={s} id={i.id} className="relative mb-8" />
                <ITitle s={s} id={i.id} size={18} plain className="relative" />
                <IText s={s} id={i.id} className="relative mt-2" />
              </div>
            </ECard>
          ))}
        </div>
      </W>
    </div>
  )
}

/* ---------- Centered minimal 3-up ---------- */
function FeaturesMinimal({ s }: { s: Section }) {
  const g = getGrid(s)
  const c = isCenter(s)
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} />
        <span aria-hidden className={cn('mt-12 block h-px w-16', c && 'mx-auto')} style={{ background: 'var(--accent)' }} />
        <div data-grid={s.id} className={cn(GRID_CLS, 'mt-12')} style={gridStyle(g)}>
          {s.items.map((i) => (
            <ECard key={i.id} s={s} id={i.id} className={cn('flex flex-col', c ? 'items-center text-center' : 'items-start')} style={{ padding: '6px 4px' }}>
              <Icon s={s} id={i.id} className="mb-7" />
              <ITitle s={s} id={i.id} size={21} />
              <IText s={s} id={i.id} className="mt-3 max-w-[36ch] text-[15.5px] leading-[1.65]" />
            </ECard>
          ))}
        </div>
      </W>
    </div>
  )
}

/* ---------- KPI / metrics ---------- */
function FeaturesMetrics({ s }: { s: Section }) {
  const g = getGrid(s)
  const { fp } = useType(s)
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} split />
        <div data-grid={s.id} className={cn(GRID_CLS, 'mt-16')} style={gridStyle(g)}>
          {s.items.map((i) => (
            <ECard key={i.id} s={s} id={i.id} className="relative flex flex-col" style={{ padding: '2px 0 2px 24px', borderLeft: '1px solid var(--line)' }}>
              <span aria-hidden className="absolute -left-px top-0 h-14 w-[2px]" style={{ background: 'var(--accent)' }} />
              <Icon s={s} id={i.id} />
              <E
                s={s}
                el={`items.${i.id}.title`}
                kind="heading"
                as="h3"
                hint="h3"
                className="mt-7 block text-balance tabular-nums"
                style={{ fontFamily: fp.display, fontWeight: fp.weight, fontSize: 'clamp(30px, 4.1cqi, 46px)', letterSpacing: '-0.035em', lineHeight: 1.04 }}
              />
              <IText s={s} id={i.id} className="mt-3 max-w-[34ch] text-[15px]" />
            </ECard>
          ))}
        </div>
      </W>
    </div>
  )
}

/* ---------- Divided grid ---------- */
function Cross({ className }: { className: string }) {
  return (
    <span aria-hidden className={cn('pointer-events-none absolute z-10 grid size-4 place-items-center', className)} style={{ color: 'var(--muted)' }}>
      <Plus size={16} strokeWidth={1.2} />
    </span>
  )
}

function FeaturesDivided({ s }: { s: Section }) {
  const g = getGrid(s)
  const c = isCenter(s)
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} split />
        <div className="relative mt-14">
          <Cross className="-left-2 -top-2" />
          <Cross className="-right-2 -top-2" />
          <Cross className="-bottom-2 -left-2" />
          <Cross className="-bottom-2 -right-2" />
          <div data-grid={s.id} className={cn(GRID_CLS, 'overflow-hidden')} style={{ ...gridStyle(g), background: g.borderColor ?? 'var(--line)', border: `1px solid ${g.borderColor ?? 'var(--line)'}`, borderRadius: g.radius ?? 0 }}>
            {s.items.map((i) => (
              <ECard key={i.id} s={s} id={i.id} className={cn('edb-in group relative flex flex-col', c && 'items-center text-center')} style={{ padding: g.pad + 8, background: g.bg ?? 'var(--bg)' }}>
                <span aria-hidden className="pointer-events-none absolute inset-0 opacity-0 transition-opacity duration-300 group-hover:opacity-100" style={{ background: 'var(--card)' }} />
                <ArrowUpRight aria-hidden size={18} className="absolute right-6 top-6 opacity-0 transition-all duration-300 group-hover:opacity-100" style={{ color: 'var(--accent)' }} />
                <Icon s={s} id={i.id} className="relative mb-12" />
                <ITitle s={s} id={i.id} size={17} plain className="relative" />
                <IText s={s} id={i.id} className="relative mt-2" />
              </ECard>
            ))}
          </div>
        </div>
      </W>
    </div>
  )
}

/* ---------- Checklist split ---------- */
function FeaturesChecklist({ s }: { s: Section }) {
  const g = getGrid(s)
  return (
    <div style={secPad(s)}>
      <W className="grid gap-12 @4xl:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)] @4xl:gap-20">
        <div>
          <Head s={s} scale={0.84} center={false} />
          <MoreLink s={s} className="mt-8" />
        </div>
        <ul data-grid={s.id} className="grid content-start" style={{ rowGap: g.gapY }}>
          {s.items.map((i, n) => (
            <ECard
              key={i.id}
              as="li"
              s={s}
              id={i.id}
              className="flex gap-4 py-6"
              style={{ borderTop: '1px solid var(--line)', borderBottom: n === s.items.length - 1 ? '1px solid var(--line)' : undefined }}
            >
              <span aria-hidden className="mt-0.5 grid size-7 shrink-0 place-items-center rounded-full" style={{ background: 'var(--accent)', color: 'var(--bg)' }}>
                <Check size={15} strokeWidth={2.8} />
              </span>
              <div className="min-w-0">
                <ITitle s={s} id={i.id} size={17} plain />
                <IText s={s} id={i.id} className="mt-1.5" />
              </div>
            </ECard>
          ))}
        </ul>
      </W>
    </div>
  )
}

/* ---------- Image + feature list ---------- */
function FeaturesImageList({ s }: { s: Section }) {
  const g = getGrid(s)
  return (
    <div style={secPad(s)}>
      <W className="grid items-center gap-12 @4xl:grid-cols-2 @4xl:gap-16">
        <div>
          <Head s={s} scale={0.8} center={false} />
          <ul data-grid={s.id} className="mt-10 grid grid-cols-1 @2xl:grid-cols-2" style={{ columnGap: g.gapX, rowGap: g.gapY }}>
            {s.items.map((i) => (
              <ECard key={i.id} as="li" s={s} id={i.id} className="flex gap-4">
                <Icon s={s} id={i.id} />
                <div className="min-w-0">
                  <ITitle s={s} id={i.id} size={16} plain />
                  <IText s={s} id={i.id} className="mt-1 text-[14px]" />
                </div>
              </ECard>
            ))}
          </ul>
        </div>
        <div className="relative isolate @4xl:order-first">
          <div aria-hidden className="absolute -inset-8 -z-10 blur-2xl" style={{ background: `radial-gradient(closest-side, ${mix('--accent', 28)}, transparent)` }} />
          <EImage s={s} className="aspect-[4/3] w-full @4xl:aspect-[4/5]" />
          <div
            aria-hidden
            className="absolute bottom-5 left-5 flex items-center gap-3 rounded-full px-4 py-2.5 shadow-[0_16px_40px_-16px_rgba(0,0,0,.45)]"
            style={{ background: 'color-mix(in srgb, var(--bg) 82%, transparent)', backdropFilter: 'blur(10px)', WebkitBackdropFilter: 'blur(10px)', border: '1px solid var(--line)' }}
          >
            <span className="relative grid size-2.5 place-items-center">
              <span className="absolute inset-0 animate-ping rounded-full opacity-60" style={{ background: 'var(--accent)', animationIterationCount: 3 }} />
              <span className="size-2.5 rounded-full" style={{ background: 'var(--accent)' }} />
            </span>
            <span className="h-1.5 w-16 rounded-full" style={{ background: mix('--fg', 22) }} />
            <span className="h-1.5 w-8 rounded-full" style={{ background: mix('--fg', 12) }} />
          </div>
        </div>
      </W>
    </div>
  )
}

/* ---------- Tabs / accordion look ---------- */
function MockWindow() {
  return (
    <div aria-hidden className="mt-auto pt-10">
      <div className="overflow-hidden rounded-[min(var(--r-card),14px)]" style={{ background: 'var(--bg)', border: '1px solid var(--line)' }}>
        <div className="flex items-center gap-1.5 px-4 py-3" style={{ borderBottom: '1px solid var(--line)' }}>
          {[0, 1, 2].map((k) => (
            <span key={k} className="size-2.5 rounded-full" style={{ background: mix('--fg', 14) }} />
          ))}
          <span className="ml-3 h-2 w-28 rounded-full" style={{ background: mix('--fg', 8) }} />
        </div>
        <div className="grid grid-cols-[1fr_2fr] gap-5 p-5">
          <div className="space-y-2.5">
            {[72, 92, 56, 80, 64].map((w, k) => (
              <span key={k} className="block h-2 rounded-full" style={{ width: `${w}%`, background: k === 1 ? 'var(--accent)' : mix('--fg', 10) }} />
            ))}
          </div>
          <div className="flex h-24 items-end gap-1.5">
            {[30, 46, 38, 60, 52, 74, 66, 90, 82, 100].map((h, k) => (
              <span key={k} className="flex-1 rounded-t-[3px]" style={{ height: `${h}%`, background: `linear-gradient(180deg, ${mix('--accent', 30 + k * 6)}, ${mix('--accent', 6)})` }} />
            ))}
          </div>
        </div>
      </div>
    </div>
  )
}

function FeaturesTabs({ s }: { s: Section }) {
  const g = getGrid(s)
  const [first, ...rest] = s.items
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} split />
        <div data-grid={s.id} className="mt-14 grid @4xl:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)]" style={{ columnGap: g.gapX, rowGap: g.gapY }}>
          {first && (
            <ECard s={s} id={first.id} className="relative flex min-h-[440px] flex-col" style={{ ...cardStyle(g), padding: g.pad + 8 }}>
              <span aria-hidden className="absolute bottom-10 left-0 top-10 w-[3px] rounded-r-full" style={{ background: 'var(--accent)' }} />
              <div className="flex items-center gap-4">
                <Icon s={s} id={first.id} />
                <span aria-hidden className="ml-auto rounded-full px-2.5 py-1 font-mono text-[11.5px]" style={{ color: 'var(--accent)', background: mix('--accent', 12) }}>
                  01 / {num(s.items.length - 1)}
                </span>
              </div>
              <ITitle s={s} id={first.id} size={30} className="mt-8" />
              <IText s={s} id={first.id} className="mt-3 max-w-xl text-[16.5px] leading-[1.65]" />
              <MockWindow />
            </ECard>
          )}
          <ul className="grid content-start" style={{ rowGap: Math.min(g.gapY, 12) || 10 }}>
            {rest.map((i) => (
              <ECard key={i.id} as="li" s={s} id={i.id} className="group flex items-start gap-4" style={{ padding: '18px 20px', border: '1px solid var(--line)', borderRadius: radius(g) }}>
                <Icon s={s} id={i.id} />
                <div className="min-w-0 flex-1">
                  <ITitle s={s} id={i.id} size={16} plain />
                  <IText s={s} id={i.id} className="mt-1 text-[14px]" />
                </div>
                <ChevronRight aria-hidden size={18} className="mt-1 shrink-0 transition-transform duration-300 group-hover:translate-x-0.5" style={{ color: 'var(--muted)' }} />
              </ECard>
            ))}
          </ul>
        </div>
      </W>
    </div>
  )
}

/* ---------- Editorial numbered rows ---------- */
function FeaturesEditorial({ s }: { s: Section }) {
  const g = getGrid(s)
  const { title, body } = useType(s)
  return (
    <div style={secPad(s)}>
      <W>
        <div className="grid gap-5 pt-6 @4xl:grid-cols-[200px_minmax(0,1fr)] @4xl:gap-12" style={{ borderTop: '2px solid var(--fg)' }}>
          <div className="@4xl:pt-3">
            <Eyebrow s={s} />
          </div>
          <div>
            <E s={s} el="title" kind="heading" as="h2" hint="h2" className="block max-w-4xl text-balance" style={title(s.style.titleSize * 1.05, 34)} />
            {s.content.body !== undefined && <E s={s} el="body" kind="text" as="p" hint="p" multiline className="mt-6 block max-w-2xl text-[18px] leading-[1.65]" style={body} />}
          </div>
        </div>
        <ol data-grid={s.id} className="mt-16 grid" style={{ rowGap: g.gapY }}>
          {s.items.map((i, n) => (
            <ECard
              key={i.id}
              as="li"
              s={s}
              id={i.id}
              className="grid gap-x-12 gap-y-3 py-9 @4xl:grid-cols-[200px_minmax(0,1fr)_minmax(0,1.15fr)_auto] @4xl:items-start"
              style={{ borderTop: '1px solid var(--line)' }}
            >
              <span aria-hidden className="font-mono text-[13px] tracking-wider @4xl:pt-2" style={{ color: 'var(--accent)' }}>
                ({num(n)})
              </span>
              <ITitle s={s} id={i.id} size={26} />
              <IText s={s} id={i.id} className="text-[16px] leading-[1.7] @4xl:pt-1" />
              <div className="hidden @4xl:block">
                <Icon s={s} id={i.id} />
              </div>
            </ECard>
          ))}
        </ol>
      </W>
    </div>
  )
}

/* ---------- Comparison cards (one highlighted) ---------- */
function FeaturesCompare({ s }: { s: Section }) {
  const g = getGrid(s)
  const hi = s.items.length >= 3 ? 1 : 0
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} eyebrow="pill" />
        <div data-grid={s.id} className={cn(GRID_CLS, 'mt-16 items-stretch')} style={gridStyle(g)}>
          {s.items.map((i, n) => {
            const on = n === hi
            return (
              <ECard
                key={i.id}
                s={s}
                id={i.id}
                className={cn('relative flex flex-col', on && '@5xl:-my-4')}
                style={
                  on
                    ? { padding: g.pad + 4, background: 'var(--fg)', color: 'var(--bg)', borderRadius: radius(g), boxShadow: `0 40px 80px -40px ${mix('--accent', 70)}, 0 0 0 1px ${mix('--accent', 40)}` }
                    : { ...cardStyle(g), border: g.border ? cardStyle(g).border : '1px solid var(--line)' }
                }
              >
                {on && <span aria-hidden className="pointer-events-none absolute inset-x-10 -top-px h-px" style={{ background: 'linear-gradient(90deg, transparent, var(--accent), transparent)' }} />}
                <div className="flex w-full items-start justify-between gap-3">
                  <Icon s={s} id={i.id} />
                  {on && s.content.highlight !== undefined && (
                    <E s={s} el="highlight" kind="badge" className="inline-block rounded-full px-3 py-1 text-[12px] font-semibold" style={{ color: 'var(--bg)', boxShadow: 'inset 0 0 0 1px color-mix(in srgb, var(--bg) 30%, transparent)' }} />
                  )}
                </div>
                <ITitle s={s} id={i.id} size={22} className="mt-8" />
                <IText s={s} id={i.id} className="mt-2.5" style={on ? { color: 'color-mix(in srgb, var(--bg) 72%, transparent)' } : undefined} />
                <div aria-hidden className="mt-auto flex w-full items-center gap-3 pt-8">
                  <span className="h-px flex-1" style={{ background: on ? 'color-mix(in srgb, var(--bg) 18%, transparent)' : 'var(--line)' }} />
                  <span className="grid size-9 place-items-center rounded-full" style={on ? { background: 'var(--accent)', color: 'var(--bg)' } : { boxShadow: 'inset 0 0 0 1px var(--line)', color: 'var(--fg)' }}>
                    <ArrowRight size={16} />
                  </span>
                </div>
              </ECard>
            )
          })}
        </div>
      </W>
    </div>
  )
}

/* ---------- Progress bars (patch 0034) ---------- */
/** The first number in a card's text (0–100) as a bar: "85% — Customer care". */
const pct = (v?: string) => {
  const m = (v ?? '').replace(/<[^>]+>/g, '').match(/(\d{1,3})(?:[.,]\d+)?/)
  return m ? Math.min(100, Math.max(0, Number(m[1]))) : 0
}
function FeaturesBars({ s }: { s: Section }) {
  return (
    <div style={secPad(s)}>
      <W className="max-w-[880px]">
        <Head s={s} />
        <div className="mt-12 grid gap-7">
          {s.items.map((i) => (
            <ECard key={i.id} s={s} id={i.id} className="block">
              <div className="flex items-baseline justify-between gap-4">
                <ITitle s={s} id={i.id} size={17} />
                <IText s={s} id={i.id} className="shrink-0 text-right text-[14px] tabular-nums" />
              </div>
              <div className="mt-2.5 h-2.5 overflow-hidden" role="presentation" style={{ background: 'var(--line)', borderRadius: 'var(--r-btn)' }}>
                <div className="h-full" style={{ width: `${pct(i.text)}%`, background: 'var(--accent)', borderRadius: 'var(--r-btn)' }} />
              </div>
            </ECard>
          ))}
        </div>
      </W>
    </div>
  )
}

/* ---------- Photo gallery (patch 0036) ---------- */
/**
 * A grid of photos (each card's Item.image; a sample photo until one is picked) with their title as
 * the caption. On the site each photo opens the lightbox (live/runtime.ts lightbox), photo by photo.
 */
function FeaturesGallery({ s }: { s: Section }) {
  const g = getGrid(s)
  const live = useLive()
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} />
        <div data-grid={s.id} className={cn(GRID_CLS, 'mt-12')} style={gridStyle(g)}>
          {s.items.map((i, n) => {
            const src = i.image || IMAGES[n % IMAGES.length].url
            return (
              <ECard key={i.id} s={s} id={i.id} className="block">
                <a href={live ? src : undefined} data-wb-lightbox={live ? s.id : undefined} className="group block overflow-hidden" style={{ borderRadius: 'var(--r-card)' }}>
                  <img src={src} alt={i.title} loading="lazy" className="aspect-[4/3] w-full object-cover transition-transform duration-500 group-hover:scale-[1.04]" />
                </a>
                <ITitle s={s} id={i.id} size={15} className="mt-3" />
              </ECard>
            )
          })}
        </div>
      </W>
    </div>
  )
}

/* ---------- Slider (patch 0039) ---------- */
/** Seconds between slides from the `autoplay` field ('' or not a number = off), kept within 2–60. */
export const carouselAutoplay = (v: string | undefined) => {
  const n = Number((v ?? '').trim().replace(',', '.'))
  return v && v.trim() && isFinite(n) && n > 0 ? Math.min(60, Math.max(2, Math.round(n))) : 0
}

/**
 * One photo at a time (each card's Item.image; a sample photo until one is picked), its title as the
 * caption and its text as an optional line under it. The track is a scroll-snap strip, so the site
 * works without scripts (swipe / scroll); live/runtime.ts carousel() shows the hidden arrows and dots
 * and wires them up, plus the optional autoplay. In the editor the strip scrolls by hand.
 */
function FeaturesCarousel({ s }: { s: Section }) {
  const live = useLive()
  const auto = carouselAutoplay(s.content.autoplay)
  const ctl = 'inline-flex size-10 shrink-0 cursor-pointer items-center justify-center rounded-full border transition-opacity disabled:cursor-default disabled:opacity-40'
  const ctlStyle = { borderColor: 'var(--line)', color: 'var(--fg)', background: 'var(--bg)' }
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} />
        <div data-wb-carousel={live ? s.id : undefined} data-wb-autoplay={live && auto ? String(auto) : undefined} className="mx-auto mt-12 max-w-5xl">
          <div data-wb-carousel-track="" className="flex snap-x snap-mandatory overflow-x-auto overscroll-x-contain [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
            {s.items.map((i, n) => {
              const src = i.image || IMAGES[n % IMAGES.length].url
              return (
                <ECard key={i.id} s={s} id={i.id} className="w-full shrink-0 snap-start snap-always">
                  <div className="overflow-hidden" style={{ borderRadius: 'var(--r-card)' }}>
                    <img src={src} alt={i.title} loading={n ? 'lazy' : undefined} draggable={false} className="aspect-[16/9] w-full object-cover" />
                  </div>
                  <div className={cn('px-2 pt-4', isCenter(s) && 'text-center')}>
                    <ITitle s={s} id={i.id} size={18} />
                    {(!live || i.text) && <IText s={s} id={i.id} className="mt-1.5" />}
                  </div>
                </ECard>
              )
            })}
          </div>
          {s.items.length > 1 && (
            <div data-wb-carousel-ui="" hidden={!!live} className="mt-6 flex items-center justify-center gap-3">
              <button type="button" data-wb-carousel-prev="" className={ctl} style={ctlStyle} tabIndex={live ? undefined : -1}>
                <ChevronLeft aria-hidden="true" className="size-5" />
              </button>
              <div className="flex flex-wrap items-center justify-center gap-1">
                {s.items.map((i, n) => (
                  <button key={i.id} type="button" data-wb-carousel-dot={String(n)} aria-current={n === 0 ? 'true' : undefined} tabIndex={live ? undefined : -1} className="group inline-flex size-6 cursor-pointer items-center justify-center">
                    <span className="block size-2.5 rounded-full bg-(--line) transition-[background-color,scale] group-aria-[current=true]:scale-125 group-aria-[current=true]:bg-(--accent)" />
                  </button>
                ))}
              </div>
              <button type="button" data-wb-carousel-next="" className={ctl} style={ctlStyle} tabIndex={live ? undefined : -1}>
                <ChevronRight aria-hidden="true" className="size-5" />
              </button>
              {auto > 0 && <button type="button" data-wb-carousel-pause="" className={cn(ctl, 'ml-2 text-[13px]')} style={ctlStyle} />}
            </div>
          )}
        </div>
      </W>
    </div>
  )
}

/* ---------- Pricing table (patch 0032) ---------- */
/**
 * One card per plan: the card title is the plan's name, the first line of its text the price (drawn
 * large with ::first-line, so it stays one editable field), the other lines what the plan includes.
 * The middle card of three or more is the featured one.
 */
function FeaturesPricing({ s }: { s: Section }) {
  const g = getGrid(s)
  const hi = s.items.length >= 3 ? 1 : -1
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} eyebrow="pill" />
        <div data-grid={s.id} className={cn(GRID_CLS, 'mt-14 items-stretch')} style={gridStyle(g)}>
          {s.items.map((i, n) => {
            const on = n === hi
            return (
              <ECard
                key={i.id}
                s={s}
                id={i.id}
                className="relative flex flex-col"
                style={{ ...cardStyle(g), border: on ? '2px solid var(--accent)' : g.border ? cardStyle(g).border : '1px solid var(--line)' }}
              >
                {on && s.content.highlight !== undefined && (
                  <div className="pointer-events-none absolute inset-x-0 -top-3.5 flex justify-center">
                    <E s={s} el="highlight" kind="badge" className="pointer-events-auto inline-block whitespace-nowrap px-3 py-1 text-[12px] font-semibold" style={{ background: 'var(--accent)', color: '#fff', borderRadius: 'var(--r-btn)' }} />
                  </div>
                )}
                <ITitle s={s} id={i.id} size={20} />
                <IText
                  s={s}
                  id={i.id}
                  className="mt-4 whitespace-pre-line text-[15px] leading-[2] first-line:text-[34px] first-line:font-bold first-line:leading-[1.6] first-line:text-(--fg)"
                />
                <div className="mt-auto pt-8">
                  <Btn s={s} el="planButton" look={on ? 'primary' : 'secondary'} size="md" className="w-full" />
                </div>
              </ECard>
            )
          })}
        </div>
      </W>
    </div>
  )
}

/* ---------- Sector designs (patch 0041) ---------- */
/** Card photo (Item.image) with a sample photo until one is picked. */
function ItemPhoto({ src, alt, className, lazy = true }: { src: string; alt: string; className?: string; lazy?: boolean }) {
  return (
    <div className={cn('overflow-hidden', className)} style={{ borderRadius: 'var(--r-card)' }}>
      <img src={src} alt={alt} loading={lazy ? 'lazy' : undefined} className="size-full object-cover transition-transform duration-700 group-hover:scale-[1.04]" />
    </div>
  )
}

/** Restaurant / café menu: a tall photo next to a dotted price list (card title = price, text = dish + description). */
function FeaturesMenu({ s }: { s: Section }) {
  const g = getGrid(s)
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} />
        <div className="mt-14 grid gap-12 @4xl:grid-cols-[minmax(0,.8fr)_minmax(0,1.2fr)] @4xl:gap-16">
          <div className="relative">
            <EImage s={s} className="aspect-[4/3] w-full @4xl:sticky @4xl:top-24 @4xl:aspect-[3/4]" />
          </div>
          <ul data-grid={s.id} className="grid content-start" style={{ rowGap: g.gapY }}>
            {s.items.map((i) => (
              <ECard key={i.id} as="li" s={s} id={i.id} className="relative flex items-start gap-3 pb-1">
                <span aria-hidden className="pointer-events-none absolute inset-x-0 top-[19px] border-b-2 border-dotted" style={{ borderColor: 'var(--line)' }} />
                <IText
                  s={s}
                  id={i.id}
                  className="relative min-w-0 flex-1 whitespace-pre-line text-[14.5px] leading-[1.6] first-line:bg-(--bg) first-line:text-[19px] first-line:font-semibold first-line:leading-[1.4] first-line:text-(--fg)"
                />
                <ITitle s={s} id={i.id} size={19} plain className="relative shrink-0 bg-(--bg) pl-2 tabular-nums" style={{ color: 'var(--accent)', lineHeight: 1.4 }} />
              </ECard>
            ))}
          </ul>
        </div>
      </W>
    </div>
  )
}

/** Services with a price line (first line of the text) on each card: clinics, salons, offices. */
function FeaturesServicePrices({ s }: { s: Section }) {
  const g = getGrid(s)
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} split />
        <div data-grid={s.id} className={cn(GRID_CLS, 'mt-14')} style={gridStyle(g)}>
          {s.items.map((i) => (
            <ECard key={i.id} s={s} id={i.id} className="group relative flex flex-col" style={{ ...cardStyle(g), border: g.border ? cardStyle(g).border : '1px solid var(--line)' }}>
              <div className="flex items-start justify-between gap-4">
                <Icon s={s} id={i.id} />
                <ArrowUpRight aria-hidden size={20} className="transition-transform duration-300 group-hover:-translate-y-0.5 group-hover:translate-x-0.5" style={{ color: 'var(--muted)' }} />
              </div>
              <ITitle s={s} id={i.id} size={21} className="mt-7" />
              <IText s={s} id={i.id} className="mt-3 whitespace-pre-line first-line:text-[14px] first-line:font-semibold first-line:leading-[2.2] first-line:text-(--accent)" />
            </ECard>
          ))}
        </div>
      </W>
    </div>
  )
}

const PORTRAITS = [PHOTOS.womanB, PHOTOS.manB, PHOTOS.womanC, PHOTOS.manC, PHOTOS.womanD, PHOTOS.manD]

/** Team members: portrait photo, name, role (first line of the text) and a short bio. */
function FeaturesTeam({ s }: { s: Section }) {
  const g = getGrid(s)
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} />
        <div data-grid={s.id} className={cn(GRID_CLS, 'mt-14')} style={gridStyle(g)}>
          {s.items.map((i, n) => (
            <ECard key={i.id} s={s} id={i.id} className={cn('group flex flex-col', isCenter(s) && 'items-center text-center')}>
              <ItemPhoto src={i.image || PORTRAITS[n % PORTRAITS.length]} alt={i.title} className="aspect-[4/5] w-full" />
              <ITitle s={s} id={i.id} size={20} className="mt-5" />
              <IText s={s} id={i.id} className="mt-1.5 whitespace-pre-line text-[14px] first-line:text-[13px] first-line:font-semibold first-line:uppercase first-line:leading-[2] first-line:tracking-[.08em] first-line:text-(--accent)" />
            </ECard>
          ))}
        </div>
      </W>
    </div>
  )
}

const WORK = [PHOTOS.cups, PHOTOS.house, PHOTOS.swatches, PHOTOS.confetti, PHOTOS.interior, PHOTOS.sketching]

/** Portfolio: a wide lead project and a two-column grid; title with an arrow, the text as the category. */
function FeaturesProjects({ s }: { s: Section }) {
  const g = getGrid(s)
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} split />
        <div data-grid={s.id} className="mt-14 grid grid-cols-1 @3xl:grid-cols-2" style={{ columnGap: g.gapX, rowGap: g.gapY }}>
          {s.items.map((i, n) => (
            <ECard key={i.id} s={s} id={i.id} className={cn('group block', n === 0 && '@3xl:col-span-2')}>
              <ItemPhoto src={i.image || WORK[n % WORK.length]} alt={i.title} lazy={n > 0} className={cn('w-full', n === 0 ? 'aspect-[4/3] @3xl:aspect-[21/9]' : 'aspect-[4/3]')} />
              <div className="mt-4 flex items-start justify-between gap-4">
                <div className="min-w-0">
                  <ITitle s={s} id={i.id} size={n === 0 ? 24 : 20} />
                  <IText s={s} id={i.id} className="mt-1 text-[14px]" />
                </div>
                <span aria-hidden className="grid size-10 shrink-0 place-items-center rounded-full transition-colors duration-300 group-hover:bg-(--btn-bg) group-hover:text-(--btn-fg)" style={{ boxShadow: 'inset 0 0 0 1px var(--line)' }}>
                  <ArrowUpRight size={18} />
                </span>
              </div>
            </ECard>
          ))}
        </div>
      </W>
    </div>
  )
}

/** Event / course schedule: the card title is the time, the text's first line the session, the rest its details. */
function FeaturesAgenda({ s }: { s: Section }) {
  const g = getGrid(s)
  const { fp } = useType(s)
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} split />
        <ol data-grid={s.id} className="mt-14 grid" style={{ rowGap: g.gapY, borderBottom: '1px solid var(--line)' }}>
          {s.items.map((i) => (
            <ECard key={i.id} as="li" s={s} id={i.id} className="grid gap-3 py-7 @3xl:grid-cols-[150px_minmax(0,1fr)_auto] @3xl:items-start @3xl:gap-8" style={{ borderTop: '1px solid var(--line)' }}>
              <ITitle s={s} id={i.id} size={26} className="tabular-nums" style={{ fontFamily: fp.display, color: 'var(--accent)', lineHeight: 1.1 }} />
              <IText s={s} id={i.id} className="whitespace-pre-line text-[15px] first-line:text-[20px] first-line:font-semibold first-line:leading-[1.5] first-line:text-(--fg)" />
              <Icon s={s} id={i.id} className="hidden @3xl:grid" />
            </ECard>
          ))}
        </ol>
      </W>
    </div>
  )
}

const GOODS = [PHOTOS.watches, PHOTOS.headphones, PHOTOS.sneaker, PHOTOS.sunglasses, PHOTOS.stool, PHOTOS.cups]

/** Shop cards: product photo, name, price (first line of the text), a short note and a cart button. */
function FeaturesProducts({ s }: { s: Section }) {
  const g = getGrid(s)
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} split />
        <div data-grid={s.id} className={cn(GRID_CLS, 'mt-14')} style={gridStyle(g)}>
          {s.items.map((i, n) => (
            <ECard key={i.id} s={s} id={i.id} className="group flex flex-col">
              <div className="relative p-3" style={{ background: 'color-mix(in srgb, var(--fg) 5%, var(--bg))', borderRadius: 'var(--r-card)' }}>
                <ItemPhoto src={i.image || GOODS[n % GOODS.length]} alt={i.title} className="aspect-square w-full" />
              </div>
              <ITitle s={s} id={i.id} size={16} plain className="mt-4" />
              <IText s={s} id={i.id} className="mt-1 whitespace-pre-line text-[13.5px] first-line:text-[17px] first-line:font-bold first-line:leading-[1.7] first-line:text-(--fg)" />
              <div className="mt-auto pt-4">
                <Btn s={s} el="cartButton" look="secondary" size="sm" className="w-full" />
              </div>
            </ECard>
          ))}
        </div>
      </W>
    </div>
  )
}

/** Three plans; the middle one is filled with the brand color and raised. */
function FeaturesPricingTiers({ s }: { s: Section }) {
  const g = getGrid(s)
  const hi = s.items.length >= 3 ? 1 : -1
  return (
    <div style={secPad(s)}>
      <W>
        <Head s={s} />
        <div data-grid={s.id} className={cn(GRID_CLS, 'mt-16 items-center')} style={gridStyle(g)}>
          {s.items.map((i, n) => {
            const on = n === hi
            return (
              <ECard
                key={i.id}
                s={s}
                id={i.id}
                className={cn('relative flex flex-col', on && '@5xl:py-12')}
                style={on ? { ...cardStyle(g), background: 'var(--btn-bg)', color: 'var(--btn-fg)', boxShadow: '0 40px 80px -40px color-mix(in srgb, var(--btn-bg) 80%, transparent)' } : { ...cardStyle(g), border: g.border ? cardStyle(g).border : '1px solid var(--line)' }}
              >
                <div className="flex items-center justify-between gap-3">
                  <Icon s={s} id={i.id} />
                  {on && s.content.highlight !== undefined && (
                    <E s={s} el="highlight" kind="badge" className="inline-block whitespace-nowrap rounded-full px-3 py-1 text-[12px] font-semibold" style={{ boxShadow: 'inset 0 0 0 1px color-mix(in srgb, var(--btn-fg) 55%, transparent)' }} />
                  )}
                </div>
                <ITitle s={s} id={i.id} size={20} className="mt-6" style={on ? { color: 'inherit' } : undefined} />
                <IText
                  s={s}
                  id={i.id}
                  className="mt-3 whitespace-pre-line text-[15px] leading-[2] first-line:text-[40px] first-line:font-bold first-line:leading-[1.5]"
                  style={on ? { color: 'inherit', opacity: 0.88 } : undefined}
                />
                <div className="mt-auto pt-8">
                  <Btn s={s} el="planButton" look={on ? 'fg' : 'secondary'} size="md" className="w-full" style={on ? { background: 'var(--btn-fg)', color: 'var(--btn-bg)' } : undefined} />
                </div>
              </ECard>
            )
          })}
        </div>
      </W>
    </div>
  )
}

export const FEATURES: KindVariants = {
  kind: 'features',
  fields: [
    { key: 'image', label: t('Image'), el: 'image', def: IMAGES[4].url },
    { key: 'primary', label: t('Link'), el: 'link', def: t('Explore all features') },
    { key: 'highlight', label: t('Featured badge'), el: 'badge', def: t('Most popular') },
    { key: 'planButton', label: t('Plan button'), el: 'button', def: t('Choose this plan') },
    { key: 'autoplay', label: t('Autoplay (seconds)'), el: 'text', def: '', hint: t('Seconds between slides; leave empty to turn autoplay off.') },
    { key: 'cartButton', label: t('Cart button'), el: 'button', def: t('Add to cart') },
  ],
  variants: [
    { id: 'default', name: t('Card grid'), tags: ['Modern', 'SaaS'], blurb: t('A card grid with a heading and icons.') },
    { id: 'bento', name: t('Bento grid'), tags: ['Modern', 'SaaS'], blurb: t('A bento layout with cards of different widths and decorative graphics.'), C: FeaturesBento },
    { id: 'icon-list', name: t('Icon list'), tags: ['Minimal', 'Corporate'], blurb: t('Two-column icon and text rows without cards.'), C: FeaturesIconList, grid: { gapX: 56, gapY: 0 } },
    { id: 'big-numbers', name: t('Big numbers'), tags: ['Editorial', 'Daring'], blurb: t('Feature rows alternating left and right with huge numbers.'), C: FeaturesNumbers, grid: { gapY: 0 } },
    { id: 'sticky', name: t('Sticky heading'), tags: ['Modern', 'SaaS'], blurb: t('A heading that stays fixed on the left while scrolling, a card grid on the right.'), C: FeaturesSticky, extras: ['primary'] },
    { id: 'glass', name: t('Dark glass cards'), tags: ['Dark', 'Glass'], blurb: t('Semi-transparent glass cards on a glowing dark background.'), C: FeaturesGlass, style: { palette: 'dark', align: 'center' }, bg: { decor: 'none' } },
    { id: 'gradient-border', name: t('Gradient border'), tags: ['Gradient', 'Modern'], blurb: t('Cards with a thin brand-colored gradient frame.'), C: FeaturesGradientBorder },
    { id: 'minimal', name: t('Plain trio'), tags: ['Minimal'], blurb: t('Centered three columns with large icons and no cards.'), C: FeaturesMinimal, style: { align: 'center' }, grid: { iconSize: 64, gapX: 40, gapY: 56 } },
    { id: 'metrics', name: t('Metrics board'), tags: ['Corporate', 'SaaS'], blurb: t('Card titles as big KPI-style numbers, texts as labels.'), C: FeaturesMetrics, grid: { gapX: 32, gapY: 56 } },
    { id: 'divided', name: t('Lined grid'), tags: ['Minimal', 'SaaS'], blurb: t('A technical grid split by thin lines with corner marks.'), C: FeaturesDivided, grid: { gapX: 1, gapY: 1 } },
    { id: 'checklist', name: t('Checklist'), tags: ['Minimal', 'Corporate'], blurb: t('Heading on the left, a feature list with check marks on the right.'), C: FeaturesChecklist, extras: ['primary'], grid: { gapY: 0 } },
    { id: 'image-list', name: t('Image and list'), tags: ['Modern', 'Corporate'], blurb: t('A short feature list with icons next to a large image.'), C: FeaturesImageList, extras: ['image'], grid: { gapX: 28, gapY: 28, iconSize: 36 } },
    { id: 'tabs', name: t('Tab view'), tags: ['Modern', 'SaaS'], blurb: t('The first feature is open in a large panel, the others as tab rows.'), C: FeaturesTabs },
    { id: 'editorial', name: t('Editorial rows'), tags: ['Editorial', 'Minimal'], blurb: t('Numbered, magazine-style rows separated by lines.'), C: FeaturesEditorial, grid: { gapY: 0 } },
    { id: 'bars', name: t('Progress bars'), tags: ['Minimal', 'Corporate'], blurb: t('A bar per card: the first number of its text is the percentage.'), C: FeaturesBars },
    { id: 'gallery', name: t('Photo gallery'), tags: ['Portfolio', 'Minimal'], blurb: t('Photos in a grid with a caption; on the site a click opens them large, one after another.'), C: FeaturesGallery, itemImages: true, style: { align: 'center' } },
    { id: 'carousel', name: t('Slider'), tags: ['Portfolio', 'Modern'], blurb: t('One photo at a time with arrows and dots; visitors can also swipe.'), C: FeaturesCarousel, itemImages: true, extras: ['autoplay'], style: { align: 'center' } },
    { id: 'pricing', name: t('Pricing table'), tags: ['SaaS', 'E-commerce', 'Corporate'], blurb: t('Plans side by side: name, price, what is included and a button; the middle one stands out.'), C: FeaturesPricing, extras: ['highlight', 'planButton'], style: { align: 'center' } },
    { id: 'compare', name: t('Comparison cards'), tags: ['Corporate', 'SaaS'], blurb: t('Cards in a pricing-table style, one of them highlighted.'), C: FeaturesCompare, extras: ['highlight'], style: { align: 'center' } },
    {
      id: 'menu',
      name: t('Menu with prices'),
      tags: ['Editorial', 'Minimal'],
      sectors: ['Restaurant', 'Café'],
      blurb: t('A food photo next to a dotted price list. Each card: the title is the price, the first line of the text the dish, the rest its description.'),
      C: FeaturesMenu,
      extras: ['image'],
      style: { palette: 'sand', align: 'center' },
      bg: { decor: 'none' },
      grid: { gapY: 26 },
      sample: {
        content: {
          eyebrow: t('Dinner menu'),
          title: t('Made today, from the market.'),
          body: t('Our menu changes with the seasons. Ask us about the dishes of the day and the wines that go with them.'),
          image: PHOTOS.spread,
        },
        items: [
          { title: t('$14'), text: t('Burrata and heirloom tomatoes\nBasil oil and toasted sourdough') },
          { title: t('$12'), text: t('Grilled octopus\nSmoked paprika, potatoes, lemon and parsley') },
          { title: t('$28'), text: t('Sea bass from the grill\nLemon butter, capers and seasonal greens') },
          { title: t('$24'), text: t('Slow-cooked lamb shoulder\nRosemary, roasted garlic, white beans') },
          { title: t('$18'), text: t('Wild mushroom risotto\nAged parmesan, thyme, a little truffle') },
          { title: t('$9'), text: t('Pistachio baklava\nWarm, with clotted cream and honey') },
        ],
      },
    },
    {
      id: 'service-prices',
      name: t('Services with prices'),
      tags: ['Corporate', 'Modern'],
      sectors: ['Health', 'Law', 'Agency', 'Education'],
      blurb: t('Service cards with an icon and a highlighted price line: the first line of each text is the price or duration.'),
      C: FeaturesServicePrices,
      sample: {
        content: {
          eyebrow: t('Treatments and prices'),
          title: t('Care for the whole family, with clear prices.'),
          body: t('Every visit starts with a short talk about what you need. Prices include a follow-up check.'),
        },
        items: [
          { title: t('General check-up'), text: t('From $90 · 45 minutes\nA full check with blood pressure, blood tests and time to talk about your results.'), icon: 'stethoscope' },
          { title: t('Dental cleaning'), text: t('From $70 · 30 minutes\nGentle cleaning and polishing, with tips for healthy gums at home.'), icon: 'smile' },
          { title: t('Physiotherapy'), text: t('From $65 · 50 minutes\nOne-to-one sessions for back, neck and sports injuries.'), icon: 'activity' },
          { title: t('Child health'), text: t('From $80 · 40 minutes\nVaccinations, growth checks and advice in a calm, child-friendly room.'), icon: 'heart' },
          { title: t('Nutrition advice'), text: t('From $60 · 45 minutes\nA plan that fits your life, with a follow-up after four weeks.'), icon: 'leaf' },
          { title: t('Home visits'), text: t('From $120 · on request\nFor patients who cannot come to the clinic, anywhere in the city.'), icon: 'home' },
        ],
      },
    },
    {
      id: 'team',
      name: t('Team with photos'),
      tags: ['Corporate', 'Modern'],
      sectors: ['Law', 'Health', 'Agency', 'Education'],
      blurb: t('Portrait photos with name, role and a short bio; the first line of each text is the role.'),
      C: FeaturesTeam,
      itemImages: true,
      grid: { cols: 4, colsT: 2, colsM: 1, gapX: 24, gapY: 44 },
      sample: {
        content: {
          eyebrow: t('Our team'),
          title: t('People you can talk to.'),
          body: t('Experienced, easy to reach and on your side from the first call to the last signature.'),
        },
        items: [
          { title: t('Elena Novak'), text: t('Managing partner\nContracts and company law, 22 years of practice.'), image: PHOTOS.womanB },
          { title: t('Daniel Reyes'), text: t('Partner\nFamily law and mediation.'), image: PHOTOS.manB },
          { title: t('Sara Lindqvist'), text: t('Senior associate\nEmployment and labour disputes.'), image: PHOTOS.womanC },
          { title: t('Marcus Webb'), text: t('Associate\nReal estate and property law.'), image: PHOTOS.manC },
        ],
      },
    },
    {
      id: 'projects',
      name: t('Project grid'),
      tags: ['Portfolio', 'Agency'],
      sectors: ['Portfolio', 'Agency'],
      blurb: t('A wide lead project and a two-column grid of photos; each with its name, category and an arrow.'),
      C: FeaturesProjects,
      itemImages: true,
      grid: { gapX: 28, gapY: 48 },
      sample: {
        content: {
          eyebrow: t('Selected work'),
          title: t('Projects we are proud of.'),
          body: t('Brand identities, websites and campaigns for companies big and small.'),
        },
        items: [
          { title: t('Northwind Coffee'), text: t('Brand identity · Packaging'), image: PHOTOS.cups },
          { title: t('Atlas Architects'), text: t('Website · Photography'), image: PHOTOS.house },
          { title: t('Bloom Studio'), text: t('Visual identity'), image: PHOTOS.swatches },
          { title: t('Harbour Festival'), text: t('Campaign · Event design'), image: PHOTOS.confetti },
          { title: t('Lumen Interiors'), text: t('Website · Art direction'), image: PHOTOS.interior },
        ],
      },
    },
    {
      id: 'agenda',
      name: t('Event schedule'),
      tags: ['Editorial', 'Modern'],
      sectors: ['Events', 'Education'],
      blurb: t('A programme in rows: the card title is the time, the first line of the text the session, the rest speaker and room.'),
      C: FeaturesAgenda,
      grid: { gapY: 0, iconSize: 22 },
      sample: {
        content: {
          eyebrow: t('Programme · Day one'),
          title: t('A full day of ideas.'),
          body: t('Talks in the main hall, workshops in the afternoon and dinner together at the end of the day.'),
        },
        items: [
          { title: '09:00', text: t('Doors open and coffee\nPick up your badge and meet the other guests.'), icon: 'coffee' },
          { title: '10:00', text: t('Opening keynote: Design for everyone\nMaya Chen, design director · Main hall'), icon: 'mic' },
          { title: '11:30', text: t('Panel: The future of the web\nFour founders on what comes next · Main hall'), icon: 'users' },
          { title: '13:00', text: t('Lunch on the terrace\nSeasonal food from local kitchens'), icon: 'utensils' },
          { title: '14:30', text: t('Hands-on workshops\nChoose one of six small-group sessions · Studios A–F'), icon: 'pen' },
          { title: '18:00', text: t('Closing talk and dinner\nMusic, drinks and one long table · Rooftop'), icon: 'music' },
        ],
      },
    },
    {
      id: 'products',
      name: t('Product cards'),
      tags: ['E-commerce', 'Minimal'],
      sectors: ['E-commerce', 'Café'],
      blurb: t('Product photos on a soft tile with name, price (first line of the text), a short note and an add-to-cart button.'),
      C: FeaturesProducts,
      itemImages: true,
      extras: ['cartButton'],
      grid: { cols: 4, colsT: 2, colsM: 2, gapX: 20, gapY: 36 },
      sample: {
        content: {
          eyebrow: t('New arrivals'),
          title: t('Made to last, chosen with care.'),
          body: t('Free delivery on orders over $50 and easy returns within 30 days.'),
        },
        items: [
          { title: t('Classic white watch'), text: t('$129\nSteel case, leather strap'), image: PHOTOS.watches },
          { title: t('Wireless headphones'), text: t('$89\n30 hours of battery'), image: PHOTOS.headphones },
          { title: t('Running shoes'), text: t('$110\nLight and breathable'), image: PHOTOS.sneaker },
          { title: t('Sunglasses'), text: t('$65\nPolarised lenses'), image: PHOTOS.sunglasses },
        ],
      },
    },
    {
      id: 'pricing-tiers',
      name: t('Plans with a filled highlight'),
      tags: ['Modern', 'SaaS', 'E-commerce'],
      sectors: ['Education', 'E-commerce', 'Agency'],
      blurb: t('Three plans with icons; the middle one is filled with the brand color and raised. The first line of each text is the price.'),
      C: FeaturesPricingTiers,
      extras: ['highlight', 'planButton'],
      style: { align: 'center' },
      sample: {
        content: {
          eyebrow: t('Prices'),
          title: t('Learn at your own pace.'),
          body: t('Start with one class or join the full course. You can switch plans at any time.'),
          planButton: t('Get started'),
        },
        items: [
          { title: t('Single class'), text: t('$29\nOne live class\nRecording for 30 days\nClass notes'), icon: 'book' },
          { title: t('Monthly'), text: t('$79 / month\nAll live classes\nAll recordings\nWeekly mentor feedback'), icon: 'calendar' },
          { title: t('Full course'), text: t('$590\nEight weeks, start to finish\nOne-to-one reviews\nCertificate at the end'), icon: 'graduation' },
        ],
      },
    },
  ],
}
