/** The widgets offered for this document, and the search the widget panel and the command search share. */
import { WIDGET_GROUPS, type Widget } from './data'
import { PAGE_LOOP_ID, pluginWidgetEntries, showsAnywhere } from './dynamic/model'
import type { PluginWidgetInfo } from './dynamic/types'
import { getHost } from './host'
import { intlLocale, t } from './i18n'

export type WidgetGroup = (typeof WIDGET_GROUPS)[number]

/** Lower case without accents, so "dugme" finds "Düğme" and "resume" finds "Résumé". */
export const fold = (s: string) =>
  s
    .toLocaleLowerCase(intlLocale())
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/ı/g, 'i')

/** How well `label` (then `words`) answers the query: 0 = not at all, higher is better. */
export function matchScore(query: string, label: string, words = ''): number {
  const q = fold(query).trim()
  if (!q) return 1
  const l = fold(label)
  if (l === q) return 5
  if (l.startsWith(q)) return 4
  if (l.includes(q)) return 3
  const all = `${l} ${fold(words)}`
  return q.split(/\s+/).every((part) => all.includes(part)) ? 2 : 0
}

/** Other names people look for, by widget id. The English ones work in every language. */
export const WIDGET_WORDS: Record<string, [en: string, own: string]> = {
  flex: ['container row column section layout', t('container row column section layout')],
  grid: ['container columns layout', t('container columns layout')],
  tabs: ['tab panel', t('tab panel')],
  accordion: ['toggle faq collapse questions', t('toggle faq collapse questions')],
  toggle: ['accordion faq collapse questions', t('toggle faq collapse questions')],
  faq: ['accordion toggle questions answers', t('toggle faq collapse questions')],
  heading: ['title h1 h2 h3', t('title h1 h2 h3')],
  paragraph: ['text editor writing', t('text editor writing')],
  image: ['photo picture', t('photo picture')],
  svg: ['icon vector image', t('icon vector image')],
  button: ['link cta call to action', t('link cta call to action')],
  'dual-button': ['link cta two buttons', t('link cta call to action')],
  youtube: ['video film', t('video film')],
  video: ['youtube vimeo film mp4', t('video film')],
  divider: ['line separator', t('line separator')],
  spacer: ['gap empty space', t('gap empty space')],
  slider: ['carousel slideshow', t('carousel slideshow')],
  gallery: ['photos images', t('photos images')],
  'map-form': ['google maps address location', t('google maps address location')],
  counter: ['number statistics', t('number statistics')],
  counters: ['number statistics', t('number statistics')],
  pricing: ['price table plans', t('price table plans')],
  form: ['contact message email', t('contact message email')],
  'social-share': ['facebook x whatsapp share', t('facebook x whatsapp share')],
  social: ['facebook instagram icons', t('facebook instagram icons')],
  html: ['code embed script', t('code embed script')],
  loop: ['blog articles news', t('blog articles news')],
  [PAGE_LOOP_ID]: ['blog articles news', t('blog articles news')],
  'nav-menu': ['navigation links', t('navigation links')],
  'star-rating': ['stars review', t('stars review')],
  toc: ['contents headings', t('contents headings')],
}

export const widgetWords = (id: string) => `${id} ${(WIDGET_WORDS[id] ?? []).join(' ')}`

/** The groups of the widget panel for this document: template widgets only in a template, shop ones with the shop on. */
export function offeredGroups(o: { template: boolean; shop: boolean }): WidgetGroup[] {
  const by = new Map<string, PluginWidgetInfo[]>()
  for (const p of getHost().pluginWidgets ?? []) by.set(p.category ?? '', [...(by.get(p.category ?? '') ?? []), p])
  const plugins = [...by].sort(([a], [z]) => a.localeCompare(z)).map(([title, list]) => ({ title, items: pluginWidgetEntries(list) }))
  return WIDGET_GROUPS.flatMap((g) => (g.dynamic === 'plugin' ? plugins.map((p) => ({ ...g, title: p.title || g.title, items: p.items as Widget[] })) : [g]))
    .filter((g) => {
      // Shop and Product widgets need Pursae Commerce (a product widget can show a chosen product on any page);
      // Product archive widgets, like Post / Archive / Search, a template's view.
      if (!g.dynamic || showsAnywhere(g.dynamic)) return true
      if (g.dynamic === 'shop' || g.dynamic === 'product') return o.shop
      if (g.dynamic === 'shop-archive') return o.shop && o.template
      return o.template
    })
    // A template has the Posts widget of its own view (Archive, Search).
    .map((g) => ({ ...g, items: g.items.filter((w) => !(o.template && w.id === PAGE_LOOP_ID)) }))
    .filter((g) => g.items.length > 0)
}
