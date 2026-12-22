import { ArrowRight, Clock, Phone } from 'lucide-react'
import { IMAGES } from '../data'
import type { Section } from '../types'
import { Btn, E, EImage, W, cn, secPad, useType } from './kit'
import { hue } from './hero-parts'
import type { KindVariants } from './types'
import { t } from '../i18n'

/** Heading and text on the left, the buttons on the right; stacks on narrow pages. */
function CtaSplit({ s }: { s: Section }) {
  const { title, body } = useType(s)
  return (
    <div style={secPad(s)}>
      <W className="grid items-center gap-8 @4xl:grid-cols-[1fr_auto] @4xl:gap-16">
        <div>
          <E s={s} el="title" kind="heading" as="h2" className="block text-balance" style={title(s.style.titleSize * 0.75, 30)} />
          <E s={s} el="body" kind="text" as="p" className="mt-4 block max-w-[560px] text-pretty text-[17px] leading-relaxed" style={body} />
        </div>
        <div className="flex flex-wrap gap-3">
          <Btn s={s} />
          <Btn s={s} el="secondary" look="secondary" />
        </div>
      </W>
    </div>
  )
}

/** The call in a framed card on a plain page. */
function CtaCard({ s }: { s: Section }) {
  const { title, body } = useType(s)
  return (
    <div style={secPad(s)}>
      <W>
        <div className="px-6 py-14 text-center @3xl:px-16 @3xl:py-20" style={{ background: 'var(--card)', border: '1px solid var(--line)', borderRadius: 'var(--r-card)' }}>
          <E s={s} el="title" kind="heading" as="h2" className="mx-auto block max-w-[760px] text-balance" style={title(s.style.titleSize * 0.8, 30)} />
          <E s={s} el="body" kind="text" as="p" className="mx-auto mt-4 block max-w-[560px] text-pretty text-[17px] leading-relaxed" style={body} />
          <div className="mt-8 flex flex-wrap justify-center gap-3">
            <Btn s={s} />
            <Btn s={s} el="secondary" look="secondary" />
          </div>
        </div>
      </W>
    </div>
  )
}

/** A photo next to the call. */
function CtaImage({ s }: { s: Section }) {
  const { title, body } = useType(s)
  return (
    <div style={secPad(s)}>
      <W className="grid items-center gap-10 @4xl:grid-cols-2 @4xl:gap-16">
        <EImage s={s} className="aspect-[4/3] w-full" />
        <div>
          <E s={s} el="title" kind="heading" as="h2" className="block text-balance" style={title(s.style.titleSize * 0.75, 30)} />
          <E s={s} el="body" kind="text" as="p" className="mt-4 block text-pretty text-[17px] leading-relaxed" style={body} />
          <div className="mt-8 flex flex-wrap gap-3">
            <Btn s={s} />
            <Btn s={s} el="secondary" look="secondary" />
          </div>
        </div>
      </W>
    </div>
  )
}

/** One line: the heading and a single button with an arrow. */
function CtaStrip({ s }: { s: Section }) {
  const { title } = useType(s)
  return (
    <div style={secPad(s)}>
      <W className="flex flex-wrap items-center justify-between gap-6">
        <E s={s} el="title" kind="heading" as="h2" className="block text-balance" style={title(Math.min(s.style.titleSize, 40), 24)} />
        <span className="inline-flex items-center gap-2">
          <Btn s={s} look="fg" />
          <ArrowRight size={18} aria-hidden style={{ color: 'var(--accent)' }} />
        </span>
      </W>
    </div>
  )
}

/* ---------- Sector designs (patch 0041) ---------- */
/** Two offers side by side: a brand-filled card with the main button, an outlined one with the second. */
function CtaDual({ s }: { s: Section }) {
  const { title, body } = useType(s)
  const card = 'flex flex-col justify-between gap-10 p-8 @3xl:p-11'
  return (
    <div style={secPad(s)}>
      <W className="grid gap-4 @4xl:grid-cols-2 @4xl:gap-5">
        <div className={cn(card, 'relative overflow-hidden')} style={{ background: 'var(--btn-bg)', color: 'var(--btn-fg)', borderRadius: 'var(--r-card)' }}>
          <div aria-hidden className="pointer-events-none absolute -bottom-20 -right-20 size-64 rounded-full border-[36px] opacity-[.12]" style={{ borderColor: 'currentColor' }} />
          <div className="relative">
            <E s={s} el="title" kind="heading" as="h2" hint="h2" className="block text-balance" style={{ ...title(s.style.titleSize * 0.55, 26), color: 'inherit' }} />
            <E s={s} el="body" kind="text" as="p" hint="p" className="mt-4 block max-w-[30rem] text-[16.5px] leading-relaxed" style={{ ...body, color: 'inherit', opacity: 0.85 }} />
          </div>
          <div className="relative flex items-center gap-3">
            <Btn s={s} size="lg" style={{ background: 'var(--btn-fg)', color: 'var(--btn-bg)' }} />
            <ArrowRight size={18} aria-hidden />
          </div>
        </div>
        <div className={card} style={{ background: 'var(--card)', border: '1px solid var(--line)', borderRadius: 'var(--r-card)' }}>
          <div>
            <E s={s} el="title2" kind="heading" as="h3" hint="h3" className="block text-balance" style={title(s.style.titleSize * 0.55, 26)} />
            <E s={s} el="body2" kind="text" as="p" hint="p" className="mt-4 block max-w-[30rem] text-[16.5px] leading-relaxed" style={body} />
          </div>
          <div>
            <Btn s={s} el="secondary" look="secondary" size="lg" />
          </div>
        </div>
      </W>
    </div>
  )
}

/** A big phone number to call, with opening hours and an online alternative. */
function CtaCall({ s }: { s: Section }) {
  const { title, body } = useType(s)
  return (
    <div style={secPad(s)}>
      <W className="flex flex-col items-center text-center">
        <span aria-hidden className="relative grid size-16 place-items-center rounded-full" style={{ background: 'var(--btn-bg)', color: 'var(--btn-fg)', boxShadow: '0 0 0 10px color-mix(in srgb, var(--btn-bg) 16%, transparent), 0 0 0 22px color-mix(in srgb, var(--btn-bg) 7%, transparent)' }}>
          <Phone size={26} />
        </span>
        <E s={s} el="title" kind="heading" as="h2" hint="h2" className="mt-10 block max-w-[760px] text-balance" style={title(s.style.titleSize * 0.72, 28)} />
        <E s={s} el="body" kind="text" as="p" hint="p" className="mt-4 block max-w-[560px] text-pretty text-[17px] leading-relaxed" style={body} />
        <E s={s} el="phone" kind="link" as="a" hint="a" className="mt-9 block whitespace-nowrap tabular-nums transition-opacity hover:opacity-80" style={{ ...title(Math.max(40, s.style.titleSize * 0.9), 30), color: 'var(--accent)', lineHeight: 1.05 }} />
        <span className="mt-4 inline-flex items-center gap-2 text-[14.5px]" style={{ color: 'var(--muted)' }}>
          <Clock size={15} aria-hidden />
          <E s={s} el="hours" kind="text" />
        </span>
        <div className="mt-9 flex flex-wrap justify-center gap-3">
          <Btn s={s} look="secondary" />
        </div>
      </W>
    </div>
  )
}

/** A rounded banner in a brand gradient with soft rings; light text and an inverted main button. */
function CtaGradient({ s }: { s: Section }) {
  const { title } = useType(s)
  return (
    <div style={secPad(s)}>
      <W>
        <div className="relative isolate overflow-hidden px-7 py-14 text-center @3xl:px-16 @3xl:py-20" style={{ borderRadius: 'calc(var(--r-card) + 6px)', background: `linear-gradient(125deg, var(--btn-bg), ${hue(40, 'var(--btn-bg)')} 55%, ${hue(85, 'var(--btn-bg)')})`, color: 'var(--btn-fg)' }}>
          <svg aria-hidden viewBox="0 0 400 400" className="pointer-events-none absolute -left-24 -top-32 -z-10 size-[460px] opacity-25" fill="none" stroke="currentColor" strokeWidth="1">
            {[60, 100, 140, 180].map((r) => (
              <circle key={r} cx="200" cy="200" r={r} />
            ))}
          </svg>
          <div aria-hidden className="pointer-events-none absolute -bottom-40 -right-24 -z-10 size-[420px] rounded-full blur-3xl" style={{ background: 'color-mix(in srgb, var(--btn-fg) 22%, transparent)' }} />
          <E s={s} el="title" kind="heading" as="h2" hint="h2" className="mx-auto block max-w-[820px] text-balance" style={{ ...title(s.style.titleSize * 0.85, 30), color: s.style.titleColor || 'inherit' }} />
          <E s={s} el="body" kind="text" as="p" hint="p" className="mx-auto mt-5 block max-w-[580px] text-pretty text-[17.5px] leading-relaxed" style={{ opacity: 0.88 }} />
          <div className="mt-10 flex flex-wrap justify-center gap-3">
            <Btn s={s} style={{ background: 'var(--btn-fg)', color: 'var(--btn-bg)' }} />
            <Btn s={s} el="secondary" look="ghost" style={{ color: 'inherit', border: '1.5px solid color-mix(in srgb, var(--btn-fg) 55%, transparent)' }} />
          </div>
        </div>
      </W>
    </div>
  )
}

export const CTA: KindVariants = {
  kind: 'cta',
  fields: [
    { key: 'image', label: t('Photo'), el: 'image', def: IMAGES[2].url },
    { key: 'title2', label: t('Second card heading'), el: 'heading', def: t('Not sure yet?') },
    { key: 'body2', label: t('Second card text'), el: 'text', multiline: true, def: t('Tell us what you need and we will help you choose.') },
    { key: 'phone', label: t('Phone'), el: 'link', def: '+90 212 555 01 01' },
    { key: 'hours', label: t('Opening hours'), el: 'text', def: t('Weekdays 09:00 – 18:00') },
  ],
  variants: [
    { id: 'default', name: t('Centered call'), tags: ['Modern'], blurb: t('A heading, a description and two buttons.') },
    { id: 'split', name: t('Text and buttons side by side'), tags: ['Corporate', 'Minimal'], blurb: t('The heading on the left, the buttons on the right.'), C: CtaSplit, style: { palette: 'light', padding: 88 } },
    { id: 'card', name: t('Framed card'), tags: ['Minimal', 'Modern'], blurb: t('The call in a framed card on a plain background.'), C: CtaCard, style: { palette: 'light', padding: 88 } },
    { id: 'dark', name: t('Dark call'), tags: ['Dark', 'Daring'], blurb: t('A heading and two buttons on a dark background.'), C: CtaSplit, style: { palette: 'dark', padding: 104 } },
    { id: 'image', name: t('With a photo'), tags: ['Agency', 'Portfolio'], blurb: t('A photo next to the heading and buttons.'), C: CtaImage, extras: ['image'], style: { palette: 'light', padding: 96 } },
    { id: 'strip', name: t('Thin strip'), tags: ['Minimal', 'SaaS'], blurb: t('One line: the heading and a single button.'), C: CtaStrip, hide: ['body', 'secondary'], style: { palette: 'brand', padding: 48 } },
    {
      id: 'dual',
      name: t('Two choices'),
      tags: ['Modern', 'Corporate'],
      sectors: ['Education', 'Agency', 'Health', 'Law'],
      blurb: t('Two cards side by side: a brand-colored one with the main button and an outlined one with the second offer.'),
      C: CtaDual,
      extras: ['title2', 'body2'],
      style: { palette: 'light', padding: 96 },
      sample: {
        content: {
          title: t('New to design? Start with the basics.'),
          body: t('Eight weeks, two evenings a week, no experience needed.'),
          primary: t('Join the beginner class'),
          title2: t('Already building websites?'),
          body2: t('Our advanced class covers design systems, accessibility and working with developers.'),
          secondary: t('See the advanced class'),
        },
      },
    },
    {
      id: 'call',
      name: t('Call us now'),
      tags: ['Minimal', 'Corporate'],
      sectors: ['Health', 'Restaurant', 'Law', 'Café'],
      blurb: t('A big phone number to tap, the opening hours and a button for booking online instead.'),
      C: CtaCall,
      extras: ['phone', 'hours'],
      hide: ['secondary'],
      style: { palette: 'soft', padding: 104 },
      sample: {
        content: {
          title: t('Need an appointment today?'),
          body: t('Call us and we will find a time that suits you, often on the same day.'),
          primary: t('Or book online'),
          hours: t('Weekdays 08:00 – 20:00 · Saturday 09:00 – 14:00'),
        },
      },
    },
    {
      id: 'gradient',
      name: t('Gradient banner'),
      tags: ['Gradient', 'Daring'],
      sectors: ['Agency', 'E-commerce', 'Events', 'Education'],
      blurb: t('A rounded banner in a brand-colored gradient with soft rings, light text and an inverted main button.'),
      C: CtaGradient,
      style: { palette: 'light', padding: 96 },
      sample: {
        content: {
          title: t('Have a project in mind?'),
          body: t('Tell us about it. We reply within a day with first ideas, a timeline and a clear price.'),
          primary: t('Start a project'),
          secondary: t('See our work'),
        },
      },
    },
  ],
}
