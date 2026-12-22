import { KINDS, cloneSection, createLayout, createSection, uid } from '../data'
import type { DocState, SavedComponent, Section, SectionKind } from '../types'
import { t } from '../i18n'
import { createVariantSection, findVariant } from './index'

/**
 * Ready-made pages of the design library (patch 0057): whole pages composed of the library's section
 * designs, so they follow the site's colours, fonts and corners like any section.
 */
export type PageCat = 'company' | 'sales' | 'work' | 'help' | 'system'
export const PAGE_CATS: { id: PageCat; name: string }[] = [
  { id: 'company', name: t('Company') },
  { id: 'sales', name: t('Sales and marketing') },
  { id: 'work', name: t('Work and references') },
  { id: 'help', name: t('Help and contact') },
  { id: 'system', name: t('Special pages') },
]

export interface PageTemplate {
  id: string
  name: string
  cat: PageCat
  /** [kind, design, texts over the design's own sample copy] */
  sections: [SectionKind, string, Record<string, string>?][]
}

export const PAGE_TEMPLATES: PageTemplate[] = [
  {
    id: 'about',
    name: t("About us"),
    cat: 'company',
    sections: [
      ['hero', 'split-left', { eyebrow: t("About us"), title: t("The people"), accent: t("behind the work."), body: t("Who we are, how we started and what we care about.") }],
      ['media', 'overlap-card'],
      ['features', 'minimal', { eyebrow: t("Our values"), title: t("What we stand for") }],
      ['steps', 'timeline', { eyebrow: t("Our story"), title: t("How we got here") }],
      ['cta', 'split'],
    ],
  },
  {
    id: 'services',
    name: t("Services"),
    cat: 'company',
    sections: [
      ['hero', 'minimal', { eyebrow: t("Services"), title: t("What we can"), accent: t("do for you.") }],
      ['features', 'default', { title: t("Our services") }],
      ['steps', 'split'],
      ['quote', 'split-photo'],
      ['cta', 'default'],
    ],
  },
  {
    id: 'team',
    name: t("Team"),
    cat: 'company',
    sections: [
      ['hero', 'minimal', { eyebrow: t("Team"), title: t("Meet the people"), accent: t("you will work with.") }],
      ['features', 'team', { title: t("Our team") }],
      ['media', 'collage', { eyebrow: t("How we work"), title: t("Small team, close contact.") }],
      ['cta', 'card', { title: t("Want to join us?"), primary: t("See open positions") }],
    ],
  },
  {
    id: 'contact',
    name: t("Contact"),
    cat: 'company',
    sections: [
      ['form', 'contact-list', { eyebrow: t("Contact"), title: t("Talk to us") }],
      ['faq', 'centered', { title: t("Before you write") }],
    ],
  },
  {
    id: 'careers',
    name: t("Careers"),
    cat: 'company',
    sections: [
      ['hero', 'bg-image', { eyebrow: t("Careers"), title: t("Do the best work"), accent: t("of your career."), primary: t("See open positions") }],
      ['features', 'icon-list', { eyebrow: t("Benefits"), title: t("Why people stay") }],
      ['faq', 'plus-cards', { eyebrow: t("Open positions"), title: t("Find your place") }],
      ['form', 'custom', { eyebrow: t("Apply"), title: t("Send your application"), primary: t("Apply") }],
    ],
  },
  {
    id: 'pricing',
    name: t("Pricing"),
    cat: 'sales',
    sections: [
      ['hero', 'minimal', { eyebrow: t("Pricing"), title: t("Simple prices,"), accent: t("no surprises.") }],
      ['features', 'pricing'],
      ['faq', 'grid-open', { title: t("Questions about prices") }],
      ['cta', 'strip'],
    ],
  },
  {
    id: 'landing',
    name: t("Landing page"),
    cat: 'sales',
    sections: [
      ['hero', 'logos'],
      ['features', 'bento'],
      ['media', 'checklist'],
      ['quote', 'stars-card'],
      ['features', 'pricing'],
      ['faq', 'default'],
      ['cta', 'dark'],
    ],
  },
  {
    id: 'product',
    name: t("Product landing page"),
    cat: 'sales',
    sections: [
      ['hero', 'product', { eyebrow: t("New"), title: t("The product"), accent: t("that makes it easy.") }],
      ['features', 'sticky'],
      ['media', 'video', { eyebrow: t("See it in action"), title: t("Two minutes tell more than two pages.") }],
      ['quote', 'stats'],
      ['cta', 'image', { title: t("Order yours today"), primary: t("Buy now") }],
    ],
  },
  {
    id: 'app',
    name: t("App landing page"),
    cat: 'sales',
    sections: [
      ['hero', 'app'],
      ['features', 'tabs'],
      ['steps', 'progress'],
      ['quote', 'social-post'],
      ['cta', 'default', { title: t("Get the app"), primary: t("Download") }],
    ],
  },
  {
    id: 'event',
    name: t("Event"),
    cat: 'sales',
    sections: [
      ['banner', 'countdown'],
      ['hero', 'bg-image', { eyebrow: t("Event"), title: t("One day,"), accent: t("many ideas."), primary: t("Register") }],
      ['steps', 'timeline-h', { eyebrow: t("Program"), title: t("The day at a glance") }],
      ['form', 'booking', { title: t("Save your seat") }],
    ],
  },
  {
    id: 'newsletter',
    name: t("Newsletter sign-up"),
    cat: 'sales',
    sections: [
      ['hero', 'email', { title: t("One good e-mail"), accent: t("a week.") }],
      ['quote', 'minimal-line'],
      ['faq', 'minimal'],
    ],
  },
  {
    id: 'portfolio',
    name: t("Portfolio"),
    cat: 'work',
    sections: [
      ['hero', 'collage', { eyebrow: t("Portfolio"), title: t("Selected"), accent: t("work.") }],
      ['features', 'gallery', { title: t("Recent projects") }],
      ['quote', 'portrait'],
      ['cta', 'image', { title: t("Have a project in mind?") }],
    ],
  },
  {
    id: 'case-study',
    name: t("Case study"),
    cat: 'work',
    sections: [
      ['hero', 'stats', { eyebrow: t("Case study"), title: t("How a small change"), accent: t("made a big difference.") }],
      ['media', 'editorial', { eyebrow: t("The challenge"), title: t("What had to change") }],
      ['steps', 'default', { eyebrow: t("The solution"), title: t("What we did") }],
      ['features', 'metrics', { eyebrow: t("The result"), title: t("Numbers after six months") }],
      ['quote', 'logo-quote'],
      ['cta', 'split'],
    ],
  },
  {
    id: 'testimonials',
    name: t("Testimonials"),
    cat: 'work',
    sections: [
      ['hero', 'testimonial', { eyebrow: t("Reviews"), title: t("What our customers"), accent: t("say about us.") }],
      ['quote', 'video'],
      ['quote', 'gradient-card'],
      ['features', 'metrics', { title: t("In numbers") }],
      ['cta', 'default'],
    ],
  },
  {
    id: 'faq',
    name: t("FAQ"),
    cat: 'help',
    sections: [
      ['faq', 'search', { eyebrow: t("Help"), title: t("How can we help?") }],
      ['faq', 'tabs', { title: t("More answers") }],
      ['cta', 'card', { title: t("Didn’t find the answer?") }],
    ],
  },
  {
    id: 'support',
    name: t("Support"),
    cat: 'help',
    sections: [
      ['hero', 'minimal', { eyebrow: t("Support"), title: t("We are here"), accent: t("to help.") }],
      ['features', 'divided', { title: t("Choose a topic") }],
      ['faq', 'sidebar-cta'],
      ['form', 'card-center', { title: t("Open a request") }],
    ],
  },
  {
    id: 'booking',
    name: t("Appointment"),
    cat: 'help',
    sections: [
      ['form', 'booking', { eyebrow: t("Appointment"), title: t("Choose a time that suits you") }],
      ['steps', 'minimal-list', { title: t("What happens next") }],
    ],
  },
  {
    id: 'coming-soon',
    name: t("Coming soon"),
    cat: 'system',
    sections: [
      ['hero', 'neon', { eyebrow: t("Coming soon"), title: t("Something new"), accent: t("is on its way."), body: t("We are putting on the finishing touches. Leave your e-mail and be the first to know.") }],
      ['form', 'newsletter', { title: t("Tell me when it opens") }],
    ],
  },
  {
    id: 'maintenance',
    name: t("Maintenance"),
    cat: 'system',
    sections: [
      ['hero', 'minimal', { eyebrow: t("Maintenance"), title: t("We will be"), accent: t("right back."), body: t("We are updating the site. Please come back in a little while.") }],
    ],
  },
  {
    id: 'members',
    name: t("Login and registration"),
    cat: 'system',
    sections: [
      ['cta', 'image', { primaryHref: '/wp-login', secondaryHref: '/wp-login?action=register', title: t("Welcome back"), body: t("Sign in to see your orders, bookings and saved items."), primary: t("Sign in"), secondary: t("Create an account") }],
      ['features', 'minimal', { title: t("Why become a member?") }],
      ['faq', 'minimal'],
    ],
  },
]

const FRAME = new Set<SectionKind>(['nav', 'footer', 'slot'])

/* ---------- Pages saved by the user ---------- */
// A saved page is one entry of the saved sections (same storage and checks): a container that carries
// this mark and holds each section of the page in a cell. It is only ever unpacked, never placed.
const PAGE_MARK = 'savedPage'
export const isSavedPage = (c: SavedComponent) => c.section.kind === 'layout' && c.section.content[PAGE_MARK] === '1'

/** The page's own sections as one saved entry; null when it has none. */
export function packPage(doc: DocState, name: string): Section | null {
  const own = doc.sections.filter((s) => !FRAME.has(s.kind))
  if (!own.length) return null
  const box = createLayout('flex', '50-50')
  return { ...box, name, content: { ...box.content, [PAGE_MARK]: '1' }, items: own.map((s) => ({ id: uid('c'), title: 'layout', text: '', sub: cloneSection(s) })) }
}
export const savedPageSections = (c: SavedComponent): Section[] => c.section.items.flatMap((i) => (i.sub ? [i.sub] : []))

/** New sections of a page template (fresh ids each time). A design that is gone falls back to the kind's first. */
export function createPage(p: PageTemplate): Section[] {
  return p.sections.map(([kind, design, texts]) => {
    const s = findVariant(kind, design) ? createVariantSection(kind, design) : createSection(kind)
    return { ...s, content: { ...s.content, ...texts } }
  })
}

const cache = new Map<string, Section[]>()
/** The template's sections for its preview. */
export function demoPage(p: PageTemplate): Section[] {
  if (!cache.has(p.id)) cache.set(p.id, createPage(p))
  return cache.get(p.id)!
}

/**
 * The document with the sections of a page template. 'replace' puts them in place of the page's content; the page's
 * header, footer and (in a site layout) the page slot stay. 'add' puts it below the content.
 */
export function pageDoc(doc: DocState, fresh: Section[], mode: 'add' | 'replace'): DocState {
  const kept = mode === 'add' ? doc.sections : doc.sections.filter((s) => FRAME.has(s.kind))
  let at = kept.length
  while (at > 0 && kept[at - 1].kind === 'footer') at--
  return { ...doc, sections: [...kept.slice(0, at), ...fresh, ...kept.slice(at)] }
}

/** The page has content of its own that 'replace' would take away. */
export const hasOwnContent = (doc: DocState) => doc.sections.some((s) => !FRAME.has(s.kind))

/** "Hero · Features · FAQ": what a template brings. */
export const pageOutline = (p: PageTemplate) => p.sections.map(([k]) => KINDS[k].name).join(' · ')
