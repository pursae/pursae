// @vitest-environment jsdom
/** The command search and the widget search, the remembered mode, the font set names. */
import { describe, expect, it } from 'vitest'
import { hostCommands } from '../../host/commands'
import { USER_KEYS } from '../../host/cms-host'
import { WIDGET_GROUPS } from '@/builder/data'
import { FONT_PRESETS } from '@/builder/fonts'
import { t } from '@/builder/i18n'
import { WIDGET_WORDS, matchScore, offeredGroups, widgetWords } from '@/builder/widgetSearch'

const find = (q: string) =>
  offeredGroups({ template: false, shop: false })
    .flatMap((g) => g.items)
    .map((w) => ({ id: w.id, n: matchScore(q, w.label, widgetWords(w.id)) }))
    .filter((x) => x.n)
    .sort((a, b) => b.n - a.n)
    .map((x) => x.id)

describe('widget search', () => {
  it('finds a widget by name first, then by its other names', () => {
    // The tests run in Turkish: both the Turkish and the English names work.
    expect(find('button')[0]).toBe('button')
    expect(find('buton')[0]).toBe('button')
    expect(find('carousel')).toContain('slider')
    expect(find('cta')).toContain('button')
    expect(find('google maps')).toContain('map-form')
    expect(find('gap')).toEqual(['spacer'])
    expect(find('qqq')).toEqual([])
  })
  it('gives other names to widgets that exist', () => {
    const ids = new Set(WIDGET_GROUPS.flatMap((g) => g.items).map((w) => w.id))
    expect(Object.keys(WIDGET_WORDS).filter((id) => !ids.has(id))).toEqual([])
  })
  it('ignores case and accents, and needs every word', () => {
    expect(matchScore('dugme', 'Düğme')).toBe(5)
    expect(matchScore('ISTATISTIK', 'Sayaç', 'sayı istatistik')).toBe(2)
    expect(matchScore('photo table', 'Photo gallery')).toBe(0)
  })
  it('offers template and shop widgets only where they work', () => {
    const titles = (o: { template: boolean; shop: boolean }) => offeredGroups(o).map((g) => g.title)
    expect(titles({ template: false, shop: false })).not.toContain(t('Shop'))
    expect(titles({ template: true, shop: true })).toEqual(expect.arrayContaining([t('Shop'), t('Archive'), t('Product archive')]))
  })
})

describe('host commands', () => {
  const ran: string[] = []
  const src = (o: object = {}) =>
    ({
      host: { templates: null, schedule: { available: true, open: () => ran.push('schedule') } },
      siteSettings: { open: () => ran.push('site') },
      pageTools: { available: true, getState: () => ({ panels: {} }), open: () => ran.push('tools') },
      revisions: { open: () => ran.push('revisions') },
      popup: null,
      ...o,
    }) as unknown as Parameters<typeof hostCommands>[0]
  it('are the rows of the builder menu', () => {
    const list = hostCommands(src())
    expect(list.map((c) => c.id)).toEqual(['site-settings', 'page-tools', 'schedule', 'revisions', 'ui-theme'])
    expect(list.at(-1)!.label).toBe('Açık mod')
    list.slice(0, 4).forEach((c) => c.run())
    expect(ran).toEqual(['site', 'tools', 'schedule', 'revisions'])
    const by = (q: string) => list.filter((c) => matchScore(q, c.label, c.words)).map((c) => c.id)
    expect(by('homepage')).toEqual(['site-settings'])
    expect(by('versions')).toEqual(['revisions'])
    expect(by('dark')).toEqual(['ui-theme'])
  })
  it('leave out what this user or page does not have', () => {
    expect(hostCommands(src({ siteSettings: null, pageTools: null, host: { templates: null, schedule: { available: false } } })).map((c) => c.id)).toEqual(['revisions', 'ui-theme'])
  })
})

it('the mode is kept per user', () => expect(USER_KEYS.has('mode')).toBe(true))
it('font set names go through the catalog', () => expect(FONT_PRESETS.map((p) => p.name)).toEqual(expect.arrayContaining(['Literary', 'Tech', 'Geometric', 'Friendly'].map((k) => t(k)))))
