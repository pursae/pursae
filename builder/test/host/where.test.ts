/** where.ts (Round B): the picture cards, the mini site map coverage and the plain sentence. */
import { describe, expect, it } from 'vitest'
import { coverage, matchPlace, overlap, placeRules, placesFor, summary, takeOverRules } from '../../host/where'
import { ruleScore } from '../../host/conditions'

const SITE = { postTypes: [{ slug: 'post', label: 'Posts', archive: true, hierarchical: false }, { slug: 'page', label: 'Pages', archive: false, hierarchical: true }], taxonomies: [{ slug: 'category', label: 'Categories', types: ['post'] }], roles: [] } as never

describe('places', () => {
  it('a header offers everywhere-style cards and matches stored rules', () => {
    expect(placesFor('header').map((p) => p.id)).toEqual(['everywhere', 'not-front', 'front', 'pages', 'posts', 'one-page'])
    expect(matchPlace('header', ['include/general'])?.place.id).toBe('everywhere')
    expect(matchPlace('header', ['exclude/singular/front_page', 'include/general'])?.place.id).toBe('not-front')
    expect(matchPlace('header', ['include/singular/page/12'])).toMatchObject({ place: { id: 'one-page' }, id: '12' })
    expect(matchPlace('header', ['include/singular/post/in/category/3'])).toBeNull()
  })

  it('a pick place needs its item', () => {
    const one = placesFor('single-post').find((p) => p.id === 'one-post')!
    expect(placeRules(one)).toBeNull()
    expect(placeRules(one, '7')).toEqual(['include/singular/post/7'])
  })
})

describe('coverage', () => {
  it('include adds, exclude takes away, a narrowed rule reaches some', () => {
    const c = coverage(['include/general', 'exclude/singular/front_page', 'exclude/singular/post/in/category/2'])
    expect(c.front).toBe('none')
    expect(c.page).toBe('all')
    expect(c.post).toBe('some')
    expect(c['404']).toBe('all')
    expect(coverage(['include/user/logged_in']).page).toBe('none')
  })

  it('overlap finds where two templates compete', () => {
    expect(overlap(coverage(['include/singular/page']), coverage(['include/general']))).toEqual(['page'])
  })
})

describe('a popup only links open', () => {
  it('is a place of its own, without rules', () => {
    expect(matchPlace('popup', [])?.place.id).toBe('link')
    expect(placeRules(placesFor('popup').find((p) => p.id === 'link')!)).toEqual([])
    expect(matchPlace('header', [])).toBeNull()
    expect(summary(SITE, [], {}, 'popup')).toMatch(/opens only from a button or link/)
    expect(summary(SITE, [], {}, 'header')).toMatch(/not shown anywhere yet/)
  })
})

describe('summary', () => {
  it('says it in one sentence', () => {
    expect(summary(SITE, ['include/general', 'exclude/singular/front_page'])).toBe('This design is shown on: Entire Site. Not on: Front Page.')
    expect(summary(SITE, ['include/singular/page/4'], { '4': 'About' })).toBe('This design is shown on: Pages: “About”.')
    expect(summary(SITE, ['include/singular/page', 'include/user/logged_in'])).toBe('This design is shown on: Pages. Visitors: only for Logged-in Users.')
    expect(summary(SITE, [])).toBe('This design is not shown anywhere yet. Choose a place above.')
  })
})

describe('"Show this design there instead" (scan 2026-12-17)', () => {
  it('scores rules like the server (webbuilder Condition.Score)', () => {
    expect(ruleScore('include/general')).toBe(10)
    expect(ruleScore('include/singular')).toBe(20)
    expect(ruleScore('include/archive')).toBe(20)
    expect(ruleScore('include/singular/page')).toBe(30)
    expect(ruleScore('include/archive/category')).toBe(30)
    expect(ruleScore('include/archive/author')).toBe(30)
    expect(ruleScore('include/singular/post/in/category/4')).toBe(40)
    expect(ruleScore('include/singular/page/child_of/4')).toBe(40)
    expect(ruleScore('include/singular/front_page')).toBe(45)
    expect(ruleScore('include/404')).toBe(45)
    expect(ruleScore('include/singular/page/12')).toBe(50)
    expect(ruleScore('include/archive/category/3')).toBe(50)
    expect(ruleScore('include/user/logged_in')).toBe(0)
  })

  it('adds the more specific rules of the other design where ours reaches too', () => {
    // Ours: everywhere (10); theirs: all pages (30). A higher priority alone never wins on pages.
    expect(takeOverRules(['include/general'], ['include/singular/page'])).toEqual(['include/singular/page'])
    // Same specificity: the priority decides, nothing to add.
    expect(takeOverRules(['include/singular/page'], ['include/singular/page'])).toEqual([])
    expect(takeOverRules(['include/general'], ['include/general'])).toEqual([])
    // Never shows our design somewhere new: their posts rule is outside our pages.
    expect(takeOverRules(['include/singular/page'], ['include/singular/post/7'])).toEqual([])
    // Their exclusions and audience rules are not copied.
    expect(takeOverRules(['include/general'], ['exclude/singular/front_page', 'include/user/logged_in'])).toEqual([])
  })
})
