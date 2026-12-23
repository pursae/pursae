import type { CSSProperties } from 'react'
import { cloneLocal, remapItemKeys } from './localStyles'
import { escapeHtml, sanitizeRich, toPlain } from './rich'
import { typeCss } from './fonts'
import { STORE_KEY, hostTemplate, loadJSON } from './host'
import {
  Box,
  SquareDashedBottom,
  CircleHelp,
  Columns2,
  Database,
  FormInput,
  Gauge,
  Heading,
  Image as ImageIcon,
  LayoutGrid,
  LayoutTemplate,
  ListCollapse,
  List,
  ListOrdered,
  Mail,
  Megaphone,
  Minus,
  MoveVertical,
  MousePointerClick,
  PanelBottom,
  PanelTop,
  PanelsTopLeft,
  Pilcrow,
  Play,
  Puzzle,
  Quote,
  RectangleHorizontal,
  Repeat,
  Send,
  Shapes,
  ShieldCheck,
  SquareCheck,
  SquarePlay,
  TextCursorInput,
  Timer,
  Type,
  ChevronsUpDown,
  LetterText,
  Zap,
  Columns3,
  CodeXml,
  type LucideIcon,
  Star,
  MapPin,
  Tag,
  BarChart3,
  Images,
  GalleryHorizontal,
  CircleDashed,
  Share2,
  Paperclip,
} from 'lucide-react'
import type {
  BgSettings,
  DecorId,
  GridSettings,
  CellType,
  ContainerBox,
  CornerId,
  DocState,
  FontPairId,
  Item,
  KindDef,
  LayoutType,
  PageLayout,
  PaletteId,
  Payload,
  Section,
  SectionKind,
  Structure,
} from './types'
import { intlLocale, t } from './i18n'
import type { FormFieldType } from './variants/form-fields'
import { CARD_CELLS, DYN_CELL_TEXT, DYN_WIDGET_GROUPS, LOOP_DEFAULTS, type DynGroup } from './dynamic/model'

export const uid = (p = 's') => `${p}_${Math.random().toString(36).slice(2, 9)}`

/* ---------- Images (Unsplash) ---------- */
const unsplash = (id: string) => `https://images.unsplash.com/${id}?auto=format&fit=crop&w=1400&q=80`
export const sized = (url: string, w: number) =>
  url.includes('images.unsplash.com') ? url.replace(/w=\d+/, `w=${w}`) : url

export const IMAGES = [
  { url: unsplash('photo-1782898669223-ab17b600d486'), alt: 'Hands typing on a laptop with a web interface open' },
  { url: unsplash('photo-1522071820081-009f0129c71c'), alt: 'A team working around laptops' },
  { url: unsplash('photo-1575318634028-6a0cfcb60c59'), alt: 'A simple workspace on a wooden desk' },
  { url: unsplash('photo-1603201667246-3c45012c6d17'), alt: 'A woman working on a laptop' },
  { url: unsplash('photo-1630233313373-a03df7d139c9'), alt: 'An iMac on a wooden desk' },
  { url: unsplash('photo-1603201667141-5a2d4c673378'), alt: 'A team meeting at their computers' },
  { url: unsplash('photo-1531591022136-eb8b0da1e6d0'), alt: 'Curved metal architectural panels' },
  { url: unsplash('photo-1462556791646-c201b8241a94'), alt: 'A building with a glass facade' },
]

export const TERMINAL = `$ docker compose up -d
✓ db       postgres:17 · healthy
✓ pursae   one binary · started

$ pursae serve
› schema migrations  up to date
› task runner        running
› wasm plugins       3 loaded, signatures ok
› http://localhost:8080  *ready*`

export const HTML_SAMPLE = `<div class="card">
  <span class="tag">Live</span>
  <h3>Write your own HTML here</h3>
  <p>This area runs real HTML and CSS: badges, tables, embed codes…</p>
  <button onclick="this.textContent='Clicked ✓'">Try it</button>
</div>
<style>
  .card { font-family: Inter, sans-serif; padding: 28px; border-radius: 16px;
          background: linear-gradient(135deg, #1b1d22, #262a33); color: #eef0f3; }
  .tag  { font-size: 11px; font-weight: 600; letter-spacing: .1em; text-transform: uppercase;
          color: #4ade80; }
  h3    { margin: 10px 0 6px; font-size: 22px; }
  p     { margin: 0 0 18px; color: #a3a8b2; line-height: 1.6; }
  button{ font: 600 14px Inter, sans-serif; padding: 10px 16px; border: 0; border-radius: 8px;
          background: #5b7cfa; color: #fff; cursor: pointer; }
</style>`

/* ---------- Site design tokens ---------- */
export const BRANDS = [
  { name: t('Blue'), value: '#4058e3' },
  { name: t('Purple'), value: '#7047eb' },
  { name: t('Green'), value: '#0f9b6c' },
  { name: t('Orange'), value: '#e8590c' },
  { name: t('Pink'), value: '#d6336c' },
  { name: t('Graphite'), value: '#2b2d33' },
]

export const FONT_PAIRS: Record<
  FontPairId,
  { name: string; display: string; weight: number; tracking: number; lh: number; italicAccent: boolean }
> = {
  elegant: { name: t('Elegant'), display: "'Instrument Serif', Georgia, serif", weight: 400, tracking: -0.01, lh: 1.02, italicAccent: true },
  modern: { name: 'Modern', display: "'Space Grotesk', Inter, sans-serif", weight: 600, tracking: -0.035, lh: 1.04, italicAccent: false },
  plain: { name: t('Plain'), display: "'Inter', sans-serif", weight: 700, tracking: -0.04, lh: 1.06, italicAccent: false },
}

export const CORNERS: Record<CornerId, { name: string; card: number; btn: number }> = {
  sharp: { name: t('Sharp'), card: 2, btn: 2 },
  soft: { name: t('Soft'), card: 12, btn: 8 },
  round: { name: t('Round'), card: 22, btn: 999 },
}

export const PALETTES: { id: PaletteId; name: string }[] = [
  { id: 'brand', name: t('Brand') },
  { id: 'dark', name: t('Dark') },
  { id: 'light', name: t('Light') },
  { id: 'soft', name: t('Gray') },
  { id: 'sand', name: t('Sand') },
]

const mix = (c: string, pct: number, w = '#fff') => `color-mix(in srgb, ${c} ${pct}%, ${w})`

export function palette(p: PaletteId, brand: string) {
  switch (p) {
    case 'brand':
      return { bg: brand, fg: '#ffffff', muted: 'rgba(255,255,255,.82)', hl: 'rgba(255,255,255,.88)', line: 'rgba(255,255,255,.22)', card: 'rgba(255,255,255,.09)', accent: '#ffffff', btnBg: '#ffffff', btnFg: brand, btn2: 'rgba(255,255,255,.75)', ov: '#ffffff', ovInk: '#111827' }
    case 'dark':
      return { bg: '#131417', fg: '#f2f3f5', muted: '#9ca1ab', hl: mix(brand, 60), line: 'rgba(255,255,255,.1)', card: '#1b1c20', accent: mix(brand, 62), btnBg: brand, btnFg: '#ffffff', btn2: 'rgba(255,255,255,.28)', ov: '#86a2ff', ovInk: '#0b1030' }
    case 'light':
      return { bg: '#ffffff', fg: '#121418', muted: '#5b616c', hl: brand, line: '#e6e7ea', card: '#f6f7f8', accent: brand, btnBg: brand, btnFg: '#ffffff', btn2: '#cfd2d8', ov: '#3d63f5', ovInk: '#ffffff' }
    case 'soft':
      return { bg: '#f1f2f4', fg: '#121418', muted: '#5b616c', hl: brand, line: '#dcdee3', card: '#ffffff', accent: brand, btnBg: brand, btnFg: '#ffffff', btn2: '#c6c9d0', ov: '#3d63f5', ovInk: '#ffffff' }
    case 'sand':
      return { bg: '#f3ece1', fg: '#2a2219', muted: '#6f6354', hl: brand, line: '#e2d7c6', card: '#faf6ef', accent: brand, btnBg: '#2a2219', btnFg: '#f3ece1', btn2: '#cbbda8', ov: '#3d63f5', ovInk: '#ffffff' }
  }
}

export function paletteVars(p: PaletteId, brand: string, bg?: string): CSSProperties {
  const v = palette(p, brand)
  return {
    '--bg': bg || v.bg,
    '--fg': v.fg,
    '--muted': v.muted,
    '--hl': v.hl,
    '--line': v.line,
    '--card': v.card,
    '--accent': v.accent,
    '--btn-bg': v.btnBg,
    '--btn-fg': v.btnFg,
    '--btn2': v.btn2,
    '--ov': v.ov,
    '--ov-ink': v.ovInk,
  } as CSSProperties
}

export const FEATURE_ICONS: Record<string, LucideIcon> = {
  box: Box,
  database: Database,
  puzzle: Puzzle,
  layout: LayoutTemplate,
  timer: Timer,
  gauge: Gauge,
  zap: Zap,
  shield: ShieldCheck,
}
const ICON_ORDER = Object.keys(FEATURE_ICONS)

/* ---------- Section kinds ---------- */
export const KINDS: Record<SectionKind, KindDef> = {
  nav: {
    name: t('Header menu'),
    icon: PanelTop,
    blurb: t('Logo, menu and button'),
    fields: [
      { key: 'logo', label: t('Logo letter'), el: 'text' },
      { key: 'brand', label: t('Site name'), el: 'heading' },
      { key: 'primary', label: t('Button'), el: 'button' },
    ],
    items: { label: t('Menu links'), add: t('Add link'), titleLabel: t('Link'), titleEl: 'link', max: 7 },
    align: false,
    spacing: false,
    pinned: true,
  },
  hero: {
    name: t('Hero'),
    icon: LayoutTemplate,
    blurb: t('Big heading, description and buttons'),
    fields: [
      { key: 'eyebrow', label: t('Small label'), el: 'badge' },
      { key: 'title', label: t('Heading'), el: 'heading' },
      { key: 'accent', label: t('Highlighted line'), el: 'heading' },
      { key: 'body', label: t('Description'), el: 'text', multiline: true },
      { key: 'primary', label: t('Main button'), el: 'button' },
      { key: 'secondary', label: t('Second button'), el: 'button' },
      { key: 'image', label: t('Photo'), el: 'image', showIf: (s) => s.content.visual === 'image' },
      { key: 'termTitle', label: t('Window title'), el: 'text', group: 'Terminal', showIf: (s) => (s.content.visual || 'terminal') === 'terminal' },
      {
        key: 'terminal',
        label: t('Terminal lines'),
        el: 'code',
        multiline: true,
        group: 'Terminal',
        hint: t('$ command · ✓ success · › info · ✗ error. Text after two spaces is dimmed; a *starred* word turns green.'),
        showIf: (s) => (s.content.visual || 'terminal') === 'terminal',
      },
      { key: 'card1Label', label: t('Bottom card · label'), el: 'text', group: t('Terminal cards'), showIf: (s) => (s.content.visual || 'terminal') === 'terminal' && s.content.floatCards !== 'off' },
      { key: 'card1Value', label: t('Bottom card · status'), el: 'text', group: t('Terminal cards'), showIf: (s) => (s.content.visual || 'terminal') === 'terminal' && s.content.floatCards !== 'off' },
      { key: 'card2Label', label: t('Top card · label'), el: 'text', group: t('Terminal cards'), showIf: (s) => (s.content.visual || 'terminal') === 'terminal' && s.content.floatCards !== 'off' },
      { key: 'card2Value', label: t('Top card · value'), el: 'text', group: t('Terminal cards'), showIf: (s) => (s.content.visual || 'terminal') === 'terminal' && s.content.floatCards !== 'off' },
      { key: 'card2Sub', label: t('Top card · description'), el: 'text', group: t('Terminal cards'), showIf: (s) => (s.content.visual || 'terminal') === 'terminal' && s.content.floatCards !== 'off' },
      { key: 'html', label: t('HTML code'), el: 'code', multiline: true, group: 'HTML', hint: t('HTML, CSS and JavaScript run in a safe frame.'), showIf: (s) => s.content.visual === 'html' },
    ],
    items: { label: t('Highlights'), add: t('Add highlight'), titleLabel: t('Highlight'), titleEl: 'badge', max: 5 },
    options: [
      {
        key: 'visual',
        label: t('Right side'),
        choices: [
          { value: 'terminal', label: 'Terminal' },
          { value: 'image', label: t('Photo') },
          { value: 'html', label: 'HTML' },
          { value: 'none', label: t('Empty') },
        ],
      },
      {
        key: 'floatCards',
        label: t('Terminal cards'),
        choices: [
          { value: '', label: t('Show') },
          { value: 'still', label: t('Static') },
          { value: 'off', label: t('Hide') },
        ],
      },
    ],
    align: true,
    spacing: true,
  },
  banner: {
    name: t('Announcement bar'),
    icon: Megaphone,
    blurb: t('A thin information strip'),
    fields: [
      { key: 'text', label: t('Announcement text'), el: 'text' },
      { key: 'link', label: t('Link text'), el: 'link' },
    ],
    align: false,
    spacing: false,
  },
  features: {
    name: t('Features'),
    icon: LayoutGrid,
    blurb: t('Tell your strengths with cards'),
    fields: [
      { key: 'eyebrow', label: t('Small label'), el: 'badge' },
      { key: 'title', label: t('Heading'), el: 'heading' },
      { key: 'body', label: t('Description'), el: 'text', multiline: true },
    ],
    items: { label: t('Cards'), add: t('Add card'), titleLabel: t('Card title'), textLabel: t('Card text'), titleEl: 'heading', textEl: 'text', max: 6 },
    align: true,
    spacing: true,
  },
  media: {
    name: t('Image and text'),
    icon: ImageIcon,
    blurb: t('A short story with a photo'),
    fields: [
      { key: 'eyebrow', label: t('Small label'), el: 'badge' },
      { key: 'title', label: t('Heading'), el: 'heading' },
      { key: 'body', label: t('Description'), el: 'text', multiline: true },
      { key: 'primary', label: t('Link'), el: 'link' },
      { key: 'image', label: t('Photo'), el: 'image' },
    ],
    options: [
      {
        key: 'imageSide',
        label: t('Where is the photo?'),
        choices: [
          { value: 'left', label: t('On the left') },
          { value: 'right', label: t('On the right') },
        ],
      },
    ],
    align: false,
    spacing: true,
  },
  steps: {
    name: t('Steps'),
    icon: ListOrdered,
    blurb: t('Explain the process as 1-2-3'),
    fields: [
      { key: 'eyebrow', label: t('Small label'), el: 'badge' },
      { key: 'title', label: t('Heading'), el: 'heading' },
    ],
    items: { label: t('Steps'), add: t('Add step'), titleLabel: t('Step'), textLabel: t('Description'), titleEl: 'heading', textEl: 'text', max: 4 },
    align: true,
    spacing: true,
  },
  quote: {
    name: t('Testimonial'),
    icon: Quote,
    blurb: t('Words from a happy customer'),
    fields: [
      { key: 'quote', label: t('Quote'), el: 'heading', multiline: true },
      { key: 'author', label: t('Person'), el: 'text' },
      { key: 'role', label: t('Job title'), el: 'text' },
    ],
    align: true,
    spacing: true,
  },
  faq: {
    name: t('FAQ'),
    icon: CircleHelp,
    blurb: t('Questions and answers'),
    fields: [
      { key: 'eyebrow', label: t('Small label'), el: 'badge' },
      { key: 'title', label: t('Heading'), el: 'heading' },
    ],
    items: { label: t('Questions'), add: t('Add question'), titleLabel: t('Question'), textLabel: t('Answer'), titleEl: 'heading', textEl: 'text', max: 8 },
    align: false,
    spacing: true,
  },
  cta: {
    name: t('Call to action'),
    icon: MousePointerClick,
    blurb: t('A strong invitation at the end of the page'),
    fields: [
      { key: 'title', label: t('Heading'), el: 'heading' },
      { key: 'body', label: t('Description'), el: 'text', multiline: true },
      { key: 'primary', label: t('Main button'), el: 'button' },
      { key: 'secondary', label: t('Second button'), el: 'button' },
    ],
    align: true,
    spacing: true,
  },
  footer: {
    name: t('Footer'),
    icon: PanelBottom,
    blurb: t('Copyright text and links'),
    fields: [
      { key: 'logo', label: t('Logo letter'), el: 'text' },
      { key: 'brand', label: t('Site name'), el: 'heading' },
      { key: 'note', label: t('Caption'), el: 'text' },
    ],
    items: { label: t('Links'), add: t('Add link'), titleLabel: t('Link'), titleEl: 'link', max: 12 },
    align: false,
    spacing: false,
    pinned: true,
  },
  text: {
    name: t('Text block'),
    icon: Type,
    blurb: t('Heading and paragraph'),
    fields: [
      { key: 'title', label: t('Heading'), el: 'heading' },
      { key: 'body', label: t('Paragraph'), el: 'text', multiline: true },
    ],
    align: true,
    spacing: true,
  },
  image: {
    name: t('Large image'),
    icon: SquarePlay,
    blurb: t('Full-width photo or video'),
    fields: [
      { key: 'image', label: t('Image'), el: 'image' },
      { key: 'caption', label: t('Caption'), el: 'text' },
    ],
    options: [
      {
        key: 'video',
        label: t('Type'),
        choices: [
          { value: '', label: t('Photo') },
          { value: '1', label: 'Video' },
        ],
      },
    ],
    align: false,
    spacing: true,
  },
  layout: {
    name: t('Layout'),
    icon: Columns3,
    blurb: t('Build your own structure with Flexbox or Grid'),
    fields: [],
    align: false,
    spacing: false,
  },
  html: {
    name: t('HTML / Code'),
    icon: CodeXml,
    blurb: t('Add your own HTML, CSS and JS code'),
    fields: [{ key: 'html', label: t('HTML code'), el: 'code', multiline: true, group: 'HTML', hint: t('HTML, CSS and JavaScript run in a safe frame.') }],
    align: false,
    spacing: true,
  },
  code: {
    name: t('Code section'),
    icon: CodeXml,
    blurb: t('A part of an imported design, kept as its own code'),
    fields: [
      { key: 'html', label: t('HTML code'), el: 'code', multiline: true, group: 'Code', hint: t('The section as the design wrote it. Click texts, links and images on the canvas to edit them.') },
      { key: 'head', label: t('Head code'), el: 'code', multiline: true, group: 'Code', hint: t('Stylesheets and scripts this section needs in the page head, one tag per line.') },
    ],
    align: false,
    spacing: false,
  },
  form: {
    name: t('Contact form'),
    icon: Mail,
    blurb: t('Let visitors write to you'),
    fields: [
      { key: 'eyebrow', label: t('Small label'), el: 'badge' },
      { key: 'title', label: t('Heading'), el: 'heading' },
      { key: 'body', label: t('Description'), el: 'text', multiline: true },
      { key: 'primary', label: t('Submit button'), el: 'button' },
    ],
    align: false,
    spacing: true,
  },
  custom: {
    name: t('Free-form section'),
    icon: Shapes,
    blurb: t('Free-form design with nested boxes and elements (site clones)'),
    fields: [],
    align: false,
    spacing: false,
  },
  loop: {
    name: t('Post loop'),
    icon: Repeat,
    blurb: t('A grid of posts from your site'),
    fields: [],
    align: false,
    spacing: true,
  },
  // Where the page goes in a site layout template: never offered in add menus (isSlot).
  slot: {
    name: t('Page content'),
    icon: SquareDashedBottom,
    blurb: t('Where each page shows its own content'),
    fields: [],
    align: false,
    spacing: false,
  },
}

/* ---------- Factories ---------- */
const it = (title: string, text = '', icon?: string) => ({ id: uid('i'), title, text, icon })

const DEFAULTS: Record<SectionKind, Omit<Section, 'id' | 'name' | 'hidden' | 'kind'>> = {
  nav: {
    content: { logo: 'S', brand: t('Your site'), primary: t('Contact us') },
    items: [t('Home'), t('About'), t('Services'), t('Blog'), t('FAQ'), t('Contact')].map((tv) => it(tv)),
    style: { palette: 'dark', align: 'left', padding: 0, titleSize: 20, hideOn: [] },
  },
  hero: {
    content: {
      eyebrow: t('Welcome'),
      title: t('A clear headline'),
      accent: t('about what you offer.'),
      body: t('Say in one or two sentences who you are, what you do and why it matters to your visitors.'),
      primary: t('Get in touch'),
      secondary: t('Learn more'),
      visual: 'image',
      image: IMAGES[0].url,
      termTitle: '~/site',
      terminal: TERMINAL,
      card1Label: t('HAPPY CUSTOMERS'),
      card1Value: '1,200+',
      card2Label: t('RATING'),
      card2Value: '4.9 / 5',
      card2Sub: t('from 300 reviews'),
      html: HTML_SAMPLE,
    },
    items: [t('Fast delivery'), t('Friendly support'), t('Fair prices'), t('Since 2015')].map((tv) => it(tv)),
    style: { palette: 'brand', align: 'left', padding: 120, titleSize: 92, hideOn: [] },
  },
  banner: {
    content: { text: t('New: we are now open on Saturdays too.'), link: t('See opening hours') },
    items: [],
    style: { palette: 'soft', align: 'center', padding: 0, titleSize: 16, hideOn: [] },
  },
  features: {
    content: {
      eyebrow: t('What we offer'),
      title: t('Everything you need, in one place.'),
      body: t('Describe the main things you offer. Keep each one short and easy to scan.'),
    },
    items: [
      it(t('Quality first'), t('Good materials and a careful check of every detail before it reaches you.'), 'box'),
      it(t('Fair prices'), t('Clear prices with no hidden costs. You know what you pay before you start.'), 'database'),
      it(t('Friendly support'), t('Real people answer your questions by phone, e-mail or in person.'), 'puzzle'),
      it(t('Made for you'), t('Tell us what you need and we shape the work around it.'), 'layout'),
      it(t('On time'), t('We agree on a date together and we keep it.'), 'timer'),
      it(t('Years of experience'), t('Hundreds of happy customers since we opened our doors.'), 'gauge'),
    ],
    style: { palette: 'light', align: 'left', padding: 112, titleSize: 56, hideOn: [] },
  },
  media: {
    content: {
      eyebrow: t('About us'),
      title: t('A few words about who we are.'),
      body: t('Tell your story: how you started, what you care about and what makes you different.'),
      primary: t('Read more'),
      image: IMAGES[0].url,
      imageSide: 'right',
    },
    items: [],
    style: { palette: 'soft', align: 'left', padding: 112, titleSize: 48, hideOn: [] },
  },
  steps: {
    content: { eyebrow: t('How it works'), title: t('Three simple steps.') },
    items: [
      it(t('Get in touch'), t('Call us or send a message and tell us what you need.')),
      it(t('Plan it together'), t('We suggest the best way and agree on a price and a date.')),
      it(t('Enjoy the result'), t('We do the work and stay with you if anything comes up.')),
    ],
    style: { palette: 'dark', align: 'left', padding: 112, titleSize: 56, hideOn: [] },
  },
  quote: {
    content: {
      quote: t('They listened carefully, kept every promise and the result was better than we hoped. We will gladly work with them again.'),
      author: t('Customer name'),
      role: t('Job title, company'),
    },
    items: [],
    style: { palette: 'sand', align: 'center', padding: 112, titleSize: 40, hideOn: [] },
  },
  faq: {
    content: { eyebrow: t('FAQ'), title: t('Frequently asked questions') },
    items: [
      it(t('How do I get started?'), t('Send us a message or call us. We answer within one business day.')),
      it(t('How long does it take?'), t('It depends on what you need; most jobs are done within a week.')),
      it(t('What does it cost?'), t('We give you a clear price before we start, with no hidden costs.')),
    ],
    style: { palette: 'light', align: 'left', padding: 112, titleSize: 52, hideOn: [] },
  },
  cta: {
    content: {
      title: t('Ready to get started?'),
      body: t('Write to us today; we usually answer within one business day.'),
      primary: t('Contact us'),
      secondary: t('See our work'),
    },
    items: [],
    style: { palette: 'brand', align: 'center', padding: 120, titleSize: 64, hideOn: [] },
  },
  footer: {
    content: { logo: 'S', brand: t('Your site'), note: t('© Your site. All rights reserved.') },
    items: [t('Home'), t('About'), t('Privacy'), t('Contact')].map((tv) => it(tv)),
    style: { palette: 'dark', align: 'left', padding: 0, titleSize: 18, hideOn: [] },
  },
  text: {
    content: { title: t('A new heading'), body: t('Write what you want to say here. Short, clear sentences are easier to read.') },
    items: [],
    style: { palette: 'light', align: 'left', padding: 88, titleSize: 44, hideOn: [] },
  },
  image: {
    content: { image: IMAGES[1].url, caption: t('Write a short caption for your picture.'), video: '' },
    items: [],
    style: { palette: 'light', align: 'left', padding: 72, titleSize: 40, hideOn: [] },
  },
  layout: {
    content: { type: 'flex', structure: '50-50' },
    items: [],
    style: { palette: 'light', align: 'left', padding: 72, titleSize: 36, hideOn: [] },
  },
  html: {
    content: { html: HTML_SAMPLE },
    items: [],
    style: { palette: 'light', align: 'left', padding: 72, titleSize: 40, hideOn: [] },
  },
  code: {
    content: { html: '', head: '', kit: '' },
    items: [],
    style: { palette: 'light', align: 'left', padding: 0, titleSize: 40, hideOn: [] },
  },
  form: {
    content: {
      eyebrow: t('Contact'),
      title: t('Write to us.'),
      body: t('Ask us anything. We answer within one business day.'),
      primary: t('Send message'),
    },
    items: [],
    style: { palette: 'soft', align: 'left', padding: 104, titleSize: 52, hideOn: [] },
  },
  custom: {
    content: {},
    items: [],
    style: { palette: 'light', align: 'left', padding: 0, titleSize: 40, hideOn: [] },
  },
  loop: {
    content: { ...LOOP_DEFAULTS },
    items: [],
    style: { palette: 'light', align: 'left', padding: 72, titleSize: 22, hideOn: [] },
  },
  slot: {
    content: {},
    items: [],
    style: { palette: 'light', align: 'left', padding: 0, titleSize: 40, hideOn: [] },
  },
}

/** Post card of a new loop section (items[0].sub): a one-column grid of post widgets. */
function loopCard(palette: PaletteId): Section['items'] {
  const card = createLayout('grid', 'g3r', { nested: true, palette })
  card.name = t('Post card')
  card.style = { ...card.style, titleSize: 22 }
  card.items = CARD_CELLS.map(([w, dyn]) => ({ id: uid('c'), title: w, text: '', dyn: { ...dyn, ...(dyn.fields ? { fields: [...dyn.fields] } : {}) } }))
  card.box = { ...defaultBox(card), ...card.box, gridCols: 1, gridRows: card.items.length, gapX: 12, gapY: 12 }
  return [{ id: uid('c'), title: 'layout', text: '', sub: card }]
}

/** Starter tree for a new free-form section: a centered box with a heading, text and button. */
function customStarter(): Section['items'] {
  const root = uid('n')
  return [
    { id: root, title: '', text: '', node: 'box', lay: { dir: 'column', gap: 16, align: 'start' } },
    { id: uid('n'), title: t('A new heading'), text: '', node: 'heading', tag: 'h2', parent: root },
    { id: uid('n'), title: t('Write what you want to say here. Short, clear sentences are easier to read.'), text: '', node: 'text', parent: root },
    { id: uid('n'), title: t('Button'), text: '', node: 'button', parent: root },
  ]
}

export function createSection(kind: SectionKind, content?: Record<string, string>): Section {
  const d = DEFAULTS[kind]
  const merged = { ...d.content, ...content }
  const layoutName = merged.type === 'grid' ? t('Grid container') : t('Flexbox container')
  return {
    id: uid(),
    kind,
    name: kind === 'layout' ? layoutName : KINDS[kind].name,
    hidden: false,
    content: merged,
    items: kind === 'layout' ? resizeCells([], merged.structure) : kind === 'custom' ? customStarter() : kind === 'loop' ? loopCard(d.style.palette) : d.items.map((i) => ({ ...i, id: uid('i') })),
    style: { ...d.style, hideOn: [] },
  }
}

/* ---------- Layout structures (Flexbox / Grid) ---------- */
const row = (n: number, y = 0): [number, number, number, number][] => Array.from({ length: n }, (_, x) => [x, y, 1, 1])

export const FLEX_STRUCTURES: Structure[] = [
  { id: 'col', cols: 1, rows: 1, cells: row(1), arrow: 'down' },
  { id: 'row', cols: 1, rows: 1, cells: row(1), arrow: 'right' },
  { id: '50-50', cols: 2, rows: 1, cells: row(2) },
  { id: '33-66', cols: 3, rows: 1, cells: [[0, 0, 1, 1], [1, 0, 2, 1]] },
  { id: '25x4', cols: 4, rows: 1, cells: row(4) },
  { id: '25-50-25', cols: 4, rows: 1, cells: [[0, 0, 1, 1], [1, 0, 2, 1], [3, 0, 1, 1]] },
  { id: '2x2', cols: 2, rows: 2, cells: [...row(2), ...row(2, 1)] },
  { id: '2/1', cols: 2, rows: 2, cells: [...row(2), [0, 1, 2, 1]] },
  { id: '1/2', cols: 2, rows: 2, cells: [[0, 0, 1, 2], [1, 0, 1, 1], [1, 1, 1, 1]] },
  { id: '3x2', cols: 3, rows: 2, cells: [...row(3), ...row(3, 1)] },
  { id: '3/1-2', cols: 3, rows: 2, cells: [...row(3), [0, 1, 1, 1], [1, 1, 2, 1]] },
  { id: '2-1/1-2', cols: 3, rows: 2, cells: [[0, 0, 2, 1], [2, 0, 1, 1], [0, 1, 1, 1], [1, 1, 2, 1]] },
]

export const GRID_STRUCTURES: Structure[] = [
  { id: 'g2c', cols: 2, rows: 1, cells: row(2) },
  { id: 'g2r', cols: 1, rows: 2, cells: [[0, 0, 1, 1], [0, 1, 1, 1]] },
  { id: 'g3c', cols: 3, rows: 1, cells: row(3) },
  { id: 'g3r', cols: 1, rows: 3, cells: [[0, 0, 1, 1], [0, 1, 1, 1], [0, 2, 1, 1]] },
  { id: 'g2x2', cols: 2, rows: 2, cells: [...row(2), ...row(2, 1)] },
  { id: 'g3x2', cols: 3, rows: 2, cells: [...row(3), ...row(3, 1)] },
]

export const getStructure = (id?: string) => [...FLEX_STRUCTURES, ...GRID_STRUCTURES].find((s) => s.id === id) ?? FLEX_STRUCTURES[2]

export const CELL_TYPES: { value: CellType; label: string }[] = [
  { value: '', label: t('Empty') },
  { value: 'heading', label: t('Heading') },
  { value: 'text', label: t('Text') },
  { value: 'button', label: t('Button') },
  { value: 'image', label: t('Image') },
  { value: 'layout', label: t('Container') },
]

/** Default text of a new cell; dynamic widget cells keep their settings in `dyn` (no text). */
export const CELL_DEFAULTS: Record<CellType, string> = {
  ...DYN_CELL_TEXT,
  '': '',
  heading: t('New heading'),
  text: t('Write a short paragraph here. What do you want to tell your visitors?'),
  button: t('Click the button'),
  image: IMAGES[2].url,
  layout: '',
}

/* ---------- Nested containers (a layout cell holding another layout section) ---------- */
/** Container levels including the top-level section (5 before patch 0045). */
export const MAX_DEPTH = 9

/**
 * Ready-made sections a container cell may hold as a widget (patch 0045): drawn by their own renderer,
 * filling the cell. Not nav / footer (pinned), code (top level only), html (privileged), loop (its
 * own card container), custom (free-form, use a container) nor banner (its dismiss closes the
 * enclosing section).
 */
export const WIDGET_KINDS: SectionKind[] = ['hero', 'features', 'steps', 'media', 'quote', 'faq', 'cta', 'text', 'image', 'form']

/**
 * A new Flexbox / Grid section. Top-level ones are boxed (1160px) or full width; nested ones fill their
 * cell with no padding of their own, like Elementor inner containers.
 */
export function createLayout(type: LayoutType, structure: string, opts: { width?: 'boxed' | 'full'; nested?: boolean; palette?: PaletteId } = {}): Section {
  const s = createSection('layout', { type, structure })
  if (opts.palette) s.style = { ...s.style, palette: opts.palette }
  const d = defaultBox(s)
  if (opts.nested) {
    s.name = type === 'grid' ? t('Inner grid') : t('Inner flexbox')
    s.box = { ...d, contentWidth: 'full', width: 100, widthUnit: '%', padding: { t: 0, r: 0, b: 0, l: 0 }, gapX: type === 'grid' ? 16 : 24, gapY: type === 'grid' ? 16 : 24 }
  } else if (opts.width === 'full') s.box = { ...d, contentWidth: 'full', width: 100, widthUnit: '%' }
  return s
}

export interface SectionLoc {
  s: Section
  /** Top-level section the container lives in. */
  root: Section
  /** Containing layout section and the cell holding `s` (nested containers only). */
  parent?: Section
  item?: Item
  /** 1 = top-level section. */
  depth: number
}

export function locate(sections: Section[], id: string | undefined): SectionLoc | undefined {
  if (!id) return undefined
  const walk = (s: Section, root: Section, depth: number, parent?: Section, item?: Item): SectionLoc | undefined => {
    if (s.id === id) return { s, root, parent, item, depth }
    for (const it of s.items) {
      if (!it.sub) continue
      const hit = walk(it.sub, root, depth + 1, s, it)
      if (hit) return hit
    }
    return undefined
  }
  for (const s of sections) {
    const hit = walk(s, s, 1)
    if (hit) return hit
  }
  return undefined
}

/** Any section by id, top-level or nested inside layout cells. */
export const findSection = (doc: Pick<DocState, 'sections'>, id: string | undefined) => locate(doc.sections, id)?.s

/** Ancestors from the top-level section down to `id`, each with the cell that leads to the next one. */
export function sectionPath(sections: Section[], id: string): { s: Section; item?: Item }[] {
  let loc = locate(sections, id)
  if (!loc) return []
  const path: { s: Section; item?: Item }[] = [{ s: loc.s }]
  while (loc?.parent && loc.item) {
    path.unshift({ s: loc.parent, item: loc.item })
    loc = locate(sections, loc.parent.id)
  }
  return path
}

/** Container levels below and including `s`. */
export function nestHeight(s: Section): number {
  return 1 + Math.max(0, ...s.items.map((i) => (i.sub ? nestHeight(i.sub) : 0)))
}

/** Keep existing cells, add empty ones or trim so the count matches the structure. */
export function resizeCells(items: Section['items'], structureId?: string) {
  const n = getStructure(structureId).cells.length
  return Array.from({ length: n }, (_, i) => items[i] ?? { id: uid('c'), title: '', text: '' })
}

export function newItem(s: Section) {
  const n = s.items.length
  const icon = s.kind === 'features' ? ICON_ORDER[n % ICON_ORDER.length] : undefined
  const def = KINDS[s.kind].items
  return it(def?.titleLabel === t('Question') ? t('New question?') : t('New {v}', { v: def?.titleLabel.toLocaleLowerCase(intlLocale()) ?? t('item') }), def?.textLabel ? t('Write a short description.') : '', icon)
}

export const initialDoc: DocState = {
  site: { brand: '#4058e3', fontPair: 'elegant', corners: 'soft' },
  sections: (['nav', 'hero', 'banner', 'features', 'media', 'steps', 'quote', 'faq', 'cta', 'footer'] as SectionKind[]).map((k) =>
    createSection(k),
  ),
}

/**
 * A pinned kind stays first (nav) / last (footer) and cannot be moved, duplicated or deleted, except
 * in a Theme Builder template, where a header or footer is ordinary content.
 */
export const isPinned = (kind: SectionKind) => !!KINDS[kind].pinned && !hostTemplate()
/** The page-content slot of a site layout: one per doc, top level, never deleted, copied, hidden or styled. */
export const isSlot = (kind: SectionKind) => kind === 'slot'

/** A new page while the theme draws the header and footer templates: the starter page without its own nav and footer. */
/** Content another editor wrote that only a code section keeps whole (pictures, embeds, tables, forms…). */
const RICH_ONLY_RE = /<(img|picture|video|audio|iframe|svg|canvas|form|input|object|embed|table|figure|script|style|button|select|textarea)\b/i

/**
 * The page's own content as editable text sections: one per heading (h1–h4), its text below it.
 * Null when it needs a code section (RICH_ONLY_RE) or there is no DOM to read it with.
 */
function textSections(html: string): Section[] | null {
  if (RICH_ONLY_RE.test(html) || typeof DOMParser === 'undefined') return null
  const body = new DOMParser().parseFromString(`<body>${html}</body>`, 'text/html').body
  const out: Section[] = []
  let title = ''
  let parts: string[] = []
  const flush = () => {
    const text = sanitizeRich(parts.join(''), { lists: true }).trim()
    if (title || toPlain(text).trim()) {
      const s = createSection('text')
      out.push({ ...s, content: { ...s.content, title, body: text } })
    }
    title = ''
    parts = []
  }
  for (const n of Array.from(body.childNodes)) {
    if (n.nodeType === 1 && /^H[1-4]$/.test((n as Element).tagName)) {
      flush()
      title = (n.textContent ?? '').trim()
    } else if (n.nodeType === 1) parts.push((n as Element).outerHTML)
    else if (n.nodeType === 3 && n.textContent?.trim()) parts.push(escapeHtml(n.textContent))
  }
  flush()
  return out
}

/**
 * A new page (patch 0026): no sections, or the page's own content written in another editor
 * (BuilderHost.startContent): plain text as text sections the beginner edits in place, anything
 * richer as one code section, so nothing is lost and nothing is invented.
 */
export const blankDoc = (html?: string | null): DocState => {
  const src = html?.trim() ?? ''
  let sections: Section[] = []
  if (src) {
    sections = textSections(src) ?? []
    if (!sections.length) {
      const s = createSection('code')
      sections = [{ ...s, name: t('Page content'), content: { ...s.content, html: src } }]
    }
  }
  return { site: { ...initialDoc.site }, sections }
}

export const siteDoc = (): DocState => ({ site: { ...initialDoc.site }, sections: initialDoc.sections.filter((s) => s.kind !== 'nav' && s.kind !== 'footer').map((s) => createSection(s.kind)) })

/** PageSettings.layout when the page has none (contract §11.4): canvas when the doc has its own top-level nav or footer. */
export const defaultPageLayout = (doc: Pick<DocState, 'sections'>): PageLayout => (doc.sections.some((s) => s.kind === 'nav' || s.kind === 'footer') ? 'canvas' : 'site')

/* ---------- Basic mode templates ---------- */
export const TEMPLATES: Payload[] = [
  { kind: 'hero', label: t('Hero') },
  { kind: 'features', label: t('Feature cards') },
  { kind: 'media', label: t('Image and text') },
  { kind: 'steps', label: t('Steps') },
  { kind: 'quote', label: t('Testimonial') },
  { kind: 'faq', label: t('FAQ') },
  { kind: 'banner', label: t('Announcement bar') },
  { kind: 'cta', label: t('Call to action') },
  { kind: 'form', label: t('Contact form') },
  { kind: 'image', label: t('Large image') },
]

/* ---------- Studio widgets ---------- */
export interface Widget {
  id: string
  label: string
  icon: LucideIcon
  isNew?: boolean
  payload: Payload
}

const w = (id: string, label: string, icon: LucideIcon, kind: SectionKind, content?: Record<string, string>, isNew?: boolean, variant?: string): Widget => ({
  id,
  label,
  icon,
  isNew,
  payload: { kind, label, content, variant },
})
/** One element: it fills the selected container cell, else a new one-cell container. */
const el = (id: string, label: string, icon: LucideIcon, cell: CellType, isNew?: boolean): Widget => ({
  id,
  label,
  icon,
  isNew,
  payload: { kind: 'layout', label, content: { type: 'flex', structure: 'col' }, cell },
})
/** One element drawn as a section (Payload.nest). */
const one = (it: Widget): Widget => ({ ...it, payload: { ...it.payload, nest: true } })
/** One field of the custom form design. */
const field = (id: string, label: string, icon: LucideIcon, type: FormFieldType): Widget => ({ id, label, icon, payload: { kind: 'form', label, variant: 'custom', field: type } })
/** A ready block: a library design of a section kind, added as its own section (patch 0030). */
const block = (id: string, label: string, icon: LucideIcon, kind: SectionKind, variant: string, items?: Payload['items'], content?: Record<string, string>): Widget => {
  const it = w(id, label, icon, kind, content, true, variant)
  return items ? { ...it, payload: { ...it.payload, items } } : it
}

/**
 * Studio widget panel. Theme Builder groups (Site, Post, Archive, Search) carry `dynamic`; the
 * editor shows them only where dynamic data exists (template mode, patch 0009).
 */
export const WIDGET_GROUPS: { title: string; items: Widget[]; dynamic?: DynGroup }[] = [
  {
    title: t('Structure'),
    items: [
      one(w('div', t('Div block'), Box, 'layout', { type: 'flex', structure: 'col' })),
      w('flex', 'Flexbox', Columns2, 'layout', { type: 'flex' }),
      w('grid', 'Grid', LayoutGrid, 'layout', { type: 'grid' }),
      one(w('tabs', t('Tabs'), PanelsTopLeft, 'layout', { type: 'flex', structure: '50-50', view: 'tabs' })),
      el('accordion', t('Accordion'), ListCollapse, 'toggle', true),
    ],
  },
  {
    title: t('Basic'),
    items: [
      el('heading', t('Heading'), Heading, 'heading'),
      el('image', t('Image'), ImageIcon, 'image'),
      el('paragraph', t('Paragraph'), Pilcrow, 'text'),
      el('svg', 'SVG', Shapes, 'image'),
      el('button', t('Button'), RectangleHorizontal, 'button'),
      one(w('youtube', 'YouTube', SquarePlay, 'image', { video: '1' })),
      one(w('divider', t('Divider'), Minus, 'banner', undefined, undefined, 'line')),
      one(w('spacer', t('Spacer'), MoveVertical, 'banner', undefined, true, 'spacer')),
      one(w('video', 'Video', Play, 'image', { video: '1' })),
      w('html', 'HTML', CodeXml, 'html', undefined, true),
    ],
  },
  {
    // Elementor's everyday widgets (icon box, counter, testimonial, countdown…) as ready designs.
    title: t('Ready blocks'),
    items: [
      w('text-section', t('Heading and text'), LetterText, 'text'),
      w('image-section', t('Large image'), ImageIcon, 'image'),
      block('steps', t('Steps'), List, 'steps', 'default'),
      block('faq', t('FAQ'), ListCollapse, 'faq', 'default'),
      block('icon-boxes', t('Icon boxes'), LayoutGrid, 'features', 'default'),
      block('counters', t('Counters'), Gauge, 'features', 'metrics', [
        { title: '250+', text: t('Happy customers') },
        { title: t('12 years'), text: t('Of experience') },
        { title: '98%', text: t('Would recommend us') },
        { title: t('24 hours'), text: t('Until we get back to you') },
      ]),
      block('pricing', t('Pricing table'), Tag, 'features', 'pricing', [
        { title: t('Starter'), text: t('$19 / month\nOne page\nEmail support\nBasic design') },
        { title: t('Standard'), text: t('$49 / month\nUp to five pages\nPriority support\nCustom design') },
        { title: t('Pro'), text: t('$99 / month\nUnlimited pages\nSupport every day\nMonthly report') },
      ], { eyebrow: t('Prices'), title: t('Simple, clear prices'), body: t('Pick the plan that suits you. You can change it any time.') }),
      block('gallery', t('Photo gallery'), Images, 'features', 'gallery', [
        { title: t('Our shop'), text: '' },
        { title: t('Our team'), text: '' },
        { title: t('At work'), text: '' },
        { title: t('Details'), text: '' },
        { title: t('Our space'), text: '' },
        { title: t('A good day'), text: '' },
      ], { eyebrow: t('Gallery'), title: t('A look inside'), body: '' }),
      block('slider', t('Slider'), GalleryHorizontal, 'features', 'carousel', [
        { title: t('Welcome'), text: '' },
        { title: t('Our newest work'), text: '' },
        { title: t('Made with care'), text: '' },
        { title: t('Behind the scenes'), text: '' },
        { title: t('See you soon'), text: '' },
      ], { eyebrow: t('Highlights'), title: t('Take a look'), body: '' }),
      block('bars', t('Progress bars'), BarChart3, 'features', 'bars', [
        { title: t('Customer care'), text: '95%' },
        { title: t('Speed'), text: '85%' },
        { title: t('Experience'), text: '90%' },
      ], { eyebrow: t('Why us'), title: t('What we are good at'), body: '' }),
      block('progress-rings', t('Progress rings'), CircleDashed, 'steps', 'progress'),
      block('social', t('Social icons'), Share2, 'banner', 'social', undefined, { text: t('Follow us') }),
      block('testimonial', t('Testimonial'), Quote, 'quote', 'default'),
      block('star-review', t('Star review'), Star, 'quote', 'stars-card'),
      block('timeline', t('Timeline'), ListOrdered, 'steps', 'timeline'),
      block('countdown', t('Countdown'), Timer, 'banner', 'countdown'),
      block('alert', t('Notice'), Megaphone, 'banner', 'notice'),
      block('call', t('Call to action'), MousePointerClick, 'cta', 'default'),
      block('map-form', t('Map and form'), MapPin, 'form', 'map'),
    ],
  },
  {
    title: 'Form',
    items: [
      w('form', t('Contact form'), FormInput, 'form'),
      // Fields: into the selected custom form (which always has its own send button), else a new form.
      field('input', t('Text field'), TextCursorInput, 'text'),
      field('email', t('Email field'), Mail, 'email'),
      field('textarea', t('Text area'), LetterText, 'textarea'),
      field('select', t('Drop-down list'), ChevronsUpDown, 'select'),
      field('checkbox', t('Checkboxes'), SquareCheck, 'checkbox'),
      field('file', t('File upload'), Paperclip, 'file'),
    ],
  },
  ...DYN_WIDGET_GROUPS,
]

/* ---------- Helpers ---------- */
export function getValue(s: Section, el: string): string {
  if (el.startsWith('items.')) {
    const [, id, f] = el.split('.')
    const item = s.items.find((i) => i.id === id)
    return item && f !== 'card' ? (f === 'text' ? item.text : f === 'icon' ? item.icon ?? '' : f === 'image' ? item.image ?? '' : item.title) : ''
  }
  return s.content[el] ?? ''
}

/** Card boxes of ready-made sections ("items.<id>.card"): selectable, styled per card over the section's card defaults. */
export const CARD_NOUN: Partial<Record<Section['kind'], string>> = { features: t('Card'), steps: t('Step'), faq: t('Question') }
export const isCardEl = (el?: string) => !!el && el.startsWith('items.') && el.endsWith('.card')

export function fieldLabel(s: Section, el: string): string {
  const def = KINDS[s.kind]
  if (isCardEl(el) && CARD_NOUN[s.kind]) return `${CARD_NOUN[s.kind]} ${s.items.findIndex((i) => i.id === el.split('.')[1]) + 1}`
  if (el.startsWith('items.') && el.endsWith('.image')) return t('Photo {v}', { v: s.items.findIndex((i) => i.id === el.split('.')[1]) + 1 })
  if (el === 'icon' || el.endsWith('.icon')) return s.kind === 'features' ? t('Card {v} · icon', { v: s.items.findIndex((i) => i.id === el.split('.')[1]) + 1 }) : t('Icon')
  if (s.kind === 'layout') return t('Cell {v}', { v: s.items.findIndex((i) => i.id === el.split('.')[1]) + 1 })
  if (s.kind === 'custom') {
    const it = s.items.find((i) => i.id === el.split('.')[1])
    const name = NODE_NAMES[it?.node ?? 'text']
    const tv = it && it.node !== 'image' && it.node !== 'icon' && it.node !== 'box' ? toPlain(it.title).split('\n')[0].trim() : ''
    return tv ? `${name} · ${tv.length > 24 ? `${tv.slice(0, 24)}…` : tv}` : name
  }
  if (el.startsWith('items.')) {
    const f = el.split('.')[2]
    return (f === 'text' ? def.items?.textLabel : def.items?.titleLabel) ?? t('Element')
  }
  return def.fields.find((f) => f.key === el)?.label ?? el
}

export function fieldKind(s: Section, el: string) {
  const def = KINDS[s.kind]
  if (isCardEl(el) && CARD_NOUN[s.kind]) return 'box'
  if (el === 'icon' || el.endsWith('.icon')) return 'icon'
  if (s.kind === 'layout') {
    const tv = s.items.find((i) => i.id === el.split('.')[1])?.title
    return tv === 'heading' || tv === 'button' || tv === 'image' ? tv : tv === 'layout' ? 'box' : 'text'
  }
  if (s.kind === 'custom') {
    const n = s.items.find((i) => i.id === el.split('.')[1])?.node
    return n === 'icon' ? 'image' : n === 'input' ? 'text' : n === 'divider' ? 'box' : n ?? 'text'
  }
  if (el.startsWith('items.')) {
    const f = el.split('.')[2]
    return (f === 'text' ? def.items?.textEl : def.items?.titleEl) ?? 'text'
  }
  return def.fields.find((f) => f.key === el)?.el ?? 'text'
}

export const EL_NAMES: Record<string, string> = {
  heading: t('Heading'),
  text: t('Paragraph'),
  button: t('Button'),
  badge: t('Label'),
  image: t('Image'),
  link: t('Link'),
  code: t('Code'),
  box: t('Box'),
  icon: t('Icon'),
}

export const NODE_NAMES: Record<import('./types').NodeType, string> = {
  box: t('Box'),
  heading: t('Heading'),
  text: t('Text'),
  button: t('Button'),
  link: t('Link'),
  image: t('Image'),
  icon: t('Icon'),
  input: t('Form field'),
  divider: t('Divider'),
}

export function sectionSummary(s: Section) {
  const c = s.content
  if (s.kind === 'layout') return t('{v} · {count}/{count2} cells filled', { v: c.type === 'grid' ? 'Grid' : 'Flexbox', count: s.items.filter((i) => i.title).length, count2: s.items.length })
  if (s.kind === 'custom') {
    const h = s.items.find((i) => i.node === 'heading')
    return h ? toPlain(h.title).split('\n')[0] : t('{count} elements', { count: s.items.length })
  }
  return toPlain(c.title || c.quote || c.text || c.brand || c.caption || '')
}


/* ---------- Container box (Elementor-style) ---------- */
export function defaultBox(s: Pick<Section, 'content'> & Partial<Pick<Section, 'kind' | 'style'>>): ContainerBox {
  const st = getStructure(s.content.structure)
  const grid = s.content.type === 'grid'
  const layout = !s.kind || s.kind === 'layout'
  // Ready-made sections start from their designed vertical spacing.
  const v = layout ? 72 : s.kind && KINDS[s.kind].spacing ? (s.style?.padding ?? 0) : 0
  return {
    contentWidth: layout ? 'boxed' : 'full',
    width: layout ? 1160 : 100,
    widthUnit: layout ? 'px' : '%',
    minHeight: 0,
    minHeightUnit: 'px',
    direction: st.arrow === 'down' ? 'column' : 'row',
    justify: 'start',
    align: 'stretch',
    wrap: true,
    stackMobile: true,
    gapX: grid ? 16 : 32,
    gapY: grid ? 16 : 32,
    gridCols: st.cols,
    gridRows: st.rows,
    margin: { t: 0, r: 0, b: 0, l: 0 },
    padding: layout ? { t: 72, r: 40, b: 72, l: 40 } : { t: v, r: 0, b: v, l: 0 },
    borderStyle: 'none',
    borderWidth: 1,
    borderColor: '#d0d4db',
    radius: 0,
    shadow: 'none',
    zIndex: 0,
  }
}

export const getBox = (s: Section): ContainerBox => ({ ...defaultBox(s), ...s.box })

export const SHADOWS: Record<ContainerBox['shadow'], string | undefined> = {
  none: undefined,
  sm: '0 1px 3px rgba(0,0,0,.12), 0 1px 2px rgba(0,0,0,.08)',
  md: '0 10px 30px -8px rgba(0,0,0,.22)',
  lg: '0 30px 70px -15px rgba(0,0,0,.35)',
}

export const box4 = (b: { t: number; r: number; b: number; l: number }) => `${b.t}px ${b.r}px ${b.b}px ${b.l}px`

/** Default cell width (%) from the chosen structure. */
/** Most cells one container holds (patch 0026: children are added freely, Elementor-style). */
export const MAX_CELLS = 24

export function cellWidth(s: Section, i: number) {
  const st = getStructure(s.content.structure)
  // More (or fewer) children than the structure drew: equal shares in a row, full width in a column.
  if (s.items.length !== st.cells.length) return getBox(s).direction.startsWith('row') ? Math.round((100 / Math.max(1, s.items.length)) * 100) / 100 : 100
  const c = st.cells[i]
  return c ? Math.round((c[2] / st.cols) * 10000) / 100 : 100
}


/** CSS for per-element overrides. Text-like kinds treat height as min-height so copy never overflows. */
export function elCss(e?: import('./types').ElStyle, kind?: import('./types').ElKind): import('react').CSSProperties {
  if (!e) return {}
  const h = e.height !== undefined ? `${e.height}${e.heightUnit ?? 'px'}` : undefined
  const soft = kind === 'heading' || kind === 'text' || kind === 'link'
  // Unset keys must not override the element's base style when spread.
  return Object.fromEntries(Object.entries({
    width: e.width !== undefined ? `${e.width}${e.widthUnit ?? 'px'}` : undefined,
    maxWidth: e.maxWidth !== undefined ? `${e.maxWidth}${e.maxWidthUnit ?? 'px'}` : e.width !== undefined ? '100%' : undefined,
    ...(h ? (soft ? { minHeight: h } : { height: h, minHeight: 0 }) : {}),
    ...(e.margin
      ? { margin: box4({ t: e.mt ?? e.margin.t, r: e.mr ?? e.margin.r, b: e.mb ?? e.margin.b, l: e.ml ?? e.margin.l }) }
      : { marginTop: e.mt, marginBottom: e.mb, marginLeft: e.ml, marginRight: e.mr }),
    padding: e.padding ? box4(e.padding) : undefined,
    fontSize: e.fontSize ? `${e.fontSize}px` : undefined,
    fontWeight: e.fontWeight || undefined,
    lineHeight: e.lineHeight || undefined,
    letterSpacing: e.letterSpacing !== undefined ? `${e.letterSpacing}em` : undefined,
    color: e.color || undefined,
    background: e.bg || undefined,
    borderRadius: e.radius || undefined,
    textAlign: e.align,
    ...typeCss(e),
  } satisfies import('react').CSSProperties).filter(([, v]) => v !== undefined))
}

/** Per-card overrides ("items.<id>.card") spread over the section's card defaults; height = min-height. */
export function cardCss(e?: import('./types').ElStyle): import('react').CSSProperties {
  if (!e) return {}
  return Object.fromEntries(Object.entries({
    background: e.bg || undefined,
    border: e.border || undefined,
    borderRadius: e.radius,
    boxShadow: e.shadow || undefined,
    padding: e.padding ? box4(e.padding) : undefined,
    ...(e.margin
      ? { margin: box4({ t: e.mt ?? e.margin.t, r: e.mr ?? e.margin.r, b: e.mb ?? e.margin.b, l: e.ml ?? e.margin.l }) }
      : { marginTop: e.mt, marginBottom: e.mb, marginLeft: e.ml, marginRight: e.mr }),
    minHeight: e.height !== undefined ? `${e.height}${e.heightUnit ?? 'px'}` : undefined,
  } satisfies import('react').CSSProperties).filter(([, v]) => v !== undefined))
}

/** Deep copy with fresh ids (section, items and element-style keys). */
export function cloneSection(src: Section, name?: string): Section {
  const map = new Map<string, string>()
  const items = src.items.map((i) => {
    const id = uid('i')
    map.set(i.id, id)
    return { ...i, id, box: i.box ? { ...i.box } : undefined, sub: i.sub ? cloneSection(i.sub) : undefined }
  })
  for (const i of items) if (i.parent && map.has(i.parent)) i.parent = map.get(i.parent)
  // Element keys follow the new item ids (the whole rest of the key: "items.<id>.a.b"); local styles too (patch 0044).
  const els: Section['els'] = remapItemKeys(src.els, map, false, (v) => ({ ...v }))
  const local = src.local ? remapItemKeys(src.local, map, false, cloneLocal) : undefined
  const cls = src.cls ? remapItemKeys(src.cls, map, false, (v) => [...v]) : undefined
  return {
    ...src,
    id: uid(),
    name: name ?? src.name,
    content: { ...src.content },
    items,
    style: { ...src.style, hideOn: [...src.style.hideOn] },
    box: src.box ? { ...src.box } : undefined,
    grid: src.grid ? { ...src.grid } : undefined,
    bg: src.bg ? { ...src.bg } : undefined,
    els,
    local,
    cls,
  }
}

/* ---------- Local persistence ---------- */
export { STORE_KEY, loadJSON, saveJSON } from './host'

/**
 * Validates a stored document (from any host) and fills fields added in later versions, so older
 * saves keep working. Returns null when the value is not a usable document.
 */
export function normalizeDoc(raw: unknown): DocState | null {
  const d = raw as DocState | null
  if (!(d && typeof d === 'object' && Array.isArray(d.sections) && d.site && d.sections.every((s) => s && s.id && s.kind in KINDS))) return null
  return {
    ...d,
    sections: d.sections.map((s) => ((s.kind === 'nav' || s.kind === 'footer') && s.content.logo === undefined ? { ...s, content: { ...s.content, logo: 'P' } } : s)),
  }
}

/** The document saved by the standalone host (localStorage), normalized. */
export function loadDoc(): DocState | null {
  return normalizeDoc(loadJSON<unknown>(STORE_KEY, null))
}


/* ---------- Item grids of ready-made sections ---------- */
export interface GridCaps {
  cols?: boolean
  gapX?: boolean
  gapY?: boolean
  cards?: boolean
  icon?: boolean
  label: string
}

export const GRID_CAPS: Partial<Record<Section['kind'], GridCaps>> = {
  features: { cols: true, gapX: true, gapY: true, cards: true, icon: true, label: t('Card grid') },
  steps: { cols: true, gapX: true, gapY: true, cards: true, label: t('Step grid') },
  faq: { gapY: true, label: t('Question list') },
  hero: { gapX: true, gapY: true, label: t('Highlight list') },
  nav: { gapX: true, label: t('Menu links') },
  footer: { gapX: true, gapY: true, label: t('Link list') },
  loop: { cols: true, gapX: true, gapY: true, label: t('Post grid') },
}

const GRID_DEFAULTS: Partial<Record<Section['kind'], Partial<GridSettings>>> = {
  features: { cols: 3, colsT: 2, colsM: 1, gapX: 16, gapY: 16, pad: 28 },
  steps: { cols: 3, colsT: 3, colsM: 1, gapX: 1, gapY: 1, pad: 32, border: false },
  faq: { gapY: 40 },
  hero: { gapX: 24, gapY: 8 },
  nav: { gapX: 24 },
  footer: { gapX: 28, gapY: 8 },
  loop: { cols: 3, colsT: 2, colsM: 1, gapX: 28, gapY: 44 },
}

export function getGrid(s: Section): GridSettings {
  return {
    cols: 3,
    colsT: 2,
    colsM: 1,
    gapX: 16,
    gapY: 16,
    pad: 28,
    border: true,
    borderW: 1,
    shadow: 'none',
    showIcon: true,
    iconSize: 40,
    ...GRID_DEFAULTS[s.kind],
    ...s.grid,
  }
}

export const repeatCols = (n: number) => `repeat(${Math.max(1, n)}, minmax(0, 1fr))`


/* ---------- Background & decor ---------- */
export const DECORS: { id: DecorId; name: string }[] = [
  { id: 'none', name: t('None') },
  { id: 'globe', name: t('Globe') },
  { id: 'rings', name: t('Rings') },
  { id: 'waves', name: t('Waves') },
  { id: 'blob', name: t('Light rays') },
  { id: 'dots', name: t('Dots') },
  { id: 'grid', name: t('Grid') },
  { id: 'custom', name: t('Custom SVG') },
]

/** Shapes that sit at a position (vs. patterns that fill the section). */
export const POSITIONED_DECOR: DecorId[] = ['globe', 'rings', 'waves', 'blob', 'custom']

const BG_DEFAULTS: Partial<Record<Section['kind'], Partial<BgSettings>>> = {
  hero: { decor: 'globe', decorOpacity: 16, decorX: 73, decorY: 50 },
  cta: { decor: 'blob', decorOpacity: 25, decorX: 8, decorY: 10, decorScale: 55 },
}

export function getBg(s: Section): BgSettings {
  return {
    type: 'color',
    gradFrom: '#4058e3',
    gradTo: '#131417',
    gradAngle: 135,
    overlay: 45,
    decor: 'none',
    decorOpacity: 16,
    decorScale: 100,
    decorX: 50,
    decorY: 50,
    decorRotate: 0,
    decorAnim: 'none',
    ...BG_DEFAULTS[s.kind],
    ...s.bg,
  }
}

/** Minimal clean-up for pasted SVG: no scripts, no inline event handlers, no javascript: URLs. */
export function sanitizeSvg(svg: string) {
  return svg
    .replace(/<script[\s\S]*?<\/script>/gi, '')
    .replace(/<foreignObject[\s\S]*?<\/foreignObject>/gi, '')
    .replace(/\son\w+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)/gi, '')
    .replace(/javascript:/gi, '')
}
