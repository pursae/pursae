import { createContext, createElement, useContext, useMemo, type CSSProperties, type ReactNode } from 'react'
import type { Item, Section } from '../types'
import { cn } from '../ui'
import { liveHref } from '../live/ctx'
import { When, attr, txt, useDyn, type DynMode } from './ctx'

/*
 * nav / footer binding (contract §11.4): `content.menu = '<location>'` takes the links from that
 * menu location, `content.logoSource = 'site'` shows the custom logo or the site title.
 *
 * The designs stay untouched: the section they draw is derived. Bound links become items with
 * `wbm-` ids (the menu's items in the editor, read-only; two placeholder templates in the
 * snapshot, one per half, so split-logo designs keep their halves and every other design draws
 * both halves one after the other). E() asks boundEl() how to draw those items and the brand.
 */

export const CONTENT_MENU = 'menu'
export const CONTENT_LOGO_SOURCE = 'logoSource'

/** Placeholder link templates of a bound menu: first and second half of the items. */
const TEMPLATES: Item[] = [
  { id: 'wbm-1', title: 'Menu', text: '' },
  { id: 'wbm-2', title: 'Menu', text: '' },
]
const PART: Record<string, string> = { 'wbm-1': '1/2', 'wbm-2': '2/2' }

/**
 * The placeholder templates of a drop-down menu (`data-wb-menu-tree="dropdown"`, contract §11.4): a
 * plain link for an item without sub-items; for a parent its link and a list the server fills with
 * all its descendants (`.wb-menu-sub`, folded into a drop-down by the site's wb-tokens CSS).
 */
export function dropdownTemplates(link: (p: { 'data-wb-loop-item'?: string }) => ReactNode): ReactNode {
  return (
    <>
      {link({ 'data-wb-loop-item': 'default' })}
      <span className="wb-menu-group" data-wb-loop-item="parent">
        {link({})}
        <span className="wb-menu-sub" data-wb-menu-sub="">
          <a data-wb-loop-item="" data-wb-slot="menu.url">
            <span data-wb-slot="menu.label" />
          </a>
        </span>
      </span>
    </>
  )
}

/** Link items drawn from a menu location (editor or placeholder); never in the stored doc. */
export const isBoundItem = (i: Pick<Item, 'id'>) => i.id.startsWith('wbm-')
/** A placeholder link template (snapshot only). */
export const isMenuTemplate = (i: Pick<Item, 'id'>) => i.id in PART

const menuLoc = (s: Section) => {
  const v = s.content[CONTENT_MENU] ?? ''
  return /^[a-z0-9_-]{1,40}$/.test(v) ? v : ''
}
const siteLogo = (s: Section) => s.content[CONTENT_LOGO_SOURCE] === 'site'

/** True when the section takes links or its logo from the site. */
export const isBound = (s: Section) => (s.kind === 'nav' || s.kind === 'footer') && (!!menuLoc(s) || siteLogo(s))

/** The section a nav / footer design draws: links from the menu, no logo letter with the site logo. */
export function boundSection(s: Section, m: DynMode): Section {
  if (!isBound(s)) return s
  const loc = menuLoc(s)
  let items = s.items
  if (loc) items = m.ph ? TEMPLATES : (m.ctx.menus[loc] ?? []).map((i) => ({ id: `wbm-${i.id}`, title: i.label, text: '', href: i.url }))
  let content = s.content
  if (siteLogo(s)) {
    content = { ...s.content }
    delete content.logo
  }
  return { ...s, items, content }
}

interface Bound {
  m: DynMode
  /** The stored section (selection, editing). */
  s: Section
}

const BoundCtx = createContext<Bound | null>(null)

/** E() reads this: set while a bound nav / footer section is drawn. */
export const useBound = () => useContext(BoundCtx)

/** Wraps a nav / footer renderer: draws the derived section when the stored one is bound. */
export function withBinding(R: (p: { s: Section }) => ReactNode) {
  function Bound({ s }: { s: Section }) {
    const m = useDyn()
    const sb = useMemo(() => boundSection(s, m), [s, m])
    const value = useMemo(() => ({ m, s }), [m, s])
    if (sb === s) return <R s={s} />
    return (
      <BoundCtx.Provider value={value}>
        <R s={sb} />
      </BoundCtx.Provider>
    )
  }
  return Bound
}

/**
 * How E() draws an element of a bound section: undefined = as usual. `select` selects the
 * section (bound elements are not edited on the canvas).
 */
export function boundEl(o: { bound: Bound; s: Section; el: string; as: string; className?: string; style: CSSProperties; value: string; preview: boolean; select: () => void }): ReactNode | undefined {
  const { bound, s, el, as, className, style, value } = o
  const { m } = bound
  const editorProps = {
    'data-el': `${s.id}:${el}`,
    onClick: (e: React.MouseEvent) => {
      e.preventDefault()
      if (o.preview) return
      e.stopPropagation()
      o.select()
    },
  }
  if (siteLogo(s) && el === 'logo') return null
  if (siteLogo(s) && el === 'brand') {
    const logo = m.ctx.site.logo
    return (
      <a className={cn('ed inline-flex items-center', className)} style={style} {...editorProps} {...attr(m, 'site.url', { href: liveHref(m.home + '/') })}>
        <When m={m} slot="site.logo" has={!!logo}>
          {(p) => <img {...p} alt="" {...attr(m, 'site.logo', logo ? { src: logo.url, width: logo.width, height: logo.height, alt: logo.alt } : {})} className="block h-[1.6em] w-auto max-w-full" />}
        </When>
        <When m={m} slot="site.logo" has={!!logo} not>
          {(p) => <span {...p} {...txt(m, 'site.title', m.ctx.site.title)} />}
        </When>
      </a>
    )
  }
  if (!el.startsWith('items.wbm-')) return undefined
  const id = el.split('.')[1]
  // Only the label is drawn: menu items have no description or icon.
  if (!el.endsWith('.title')) return null
  if (m.ph) {
    const loc = menuLoc(s)
    const link = (p: { 'data-wb-loop-item'?: string }) => createElement(as, { className: cn('ed', className), style, 'data-el': `${s.id}:${el}`, ...p, 'data-wb-slot': 'menu.url' }, <span data-wb-slot="menu.label" />)
    // A navigation's sub-menus fold out as drop-downs; a footer lists the top level as before.
    if (s.kind !== 'nav')
      return (
        <span className="contents" data-wb-menu-loc={loc} data-wb-loop-part={PART[id]}>
          {link({ 'data-wb-loop-item': '' })}
        </span>
      )
    return (
      <span className="contents" data-wb-menu-loc={loc} data-wb-loop-part={PART[id]} data-wb-menu-tree="dropdown">
        {dropdownTemplates(link)}
      </span>
    )
  }
  const item = s.items.find((i) => i.id === id)
  return createElement(as, { className: cn('ed', className), style, ...editorProps, href: as === 'a' ? liveHref(item?.href) : undefined }, value)
}
