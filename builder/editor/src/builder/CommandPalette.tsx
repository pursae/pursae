import { useEffect, useMemo, useRef, useState } from 'react'
import { Bookmark, Contrast, CornerDownLeft, Eye, Globe, History, Keyboard, Layers, Monitor, Redo2, RotateCcw, Rocket, Search, SlidersHorizontal, Smartphone, Sparkles, Tablet, Undo2, Columns2, LayoutGrid, LayoutTemplate, type LucideIcon } from 'lucide-react'
import { KINDS, TEMPLATES } from './data'
import { openLibrary } from './variants/libraryState'
import { Modal } from './Dialogs'
import { insertBounds, useB } from './store'
import { cn } from './ui'
import { useDynamic } from './dynamic/ctx'
import { getHost, hostTemplate } from './host'
import { t } from './i18n'
import { matchScore, offeredGroups, widgetWords } from './widgetSearch'

interface Cmd {
  id: string
  group: string
  label: string
  hint?: string
  /** Other names it is found by. */
  words?: string
  icon: LucideIcon
  run: () => void
}

export function CommandPalette() {
  const b = useB()
  const [q, setQ] = useState('')
  const [active, setActive] = useState(0)
  const list = useRef<HTMLDivElement>(null)
  const shop = !!useDynamic().shop

  useEffect(() => {
    if (b.paletteOpen) {
      setQ('')
      setActive(0)
    }
  }, [b.paletteOpen])

  const cmds = useMemo<Cmd[]>(() => {
    const out: Cmd[] = []
    b.doc.sections.forEach((s, i) =>
      out.push({ id: `go-${s.id}`, group: t('Go to sections'), label: s.name, hint: t('Section {v}', { v: i + 1 }), icon: KINDS[s.kind].icon, run: () => b.select({ sectionId: s.id }, { scroll: true }) }),
    )
    const max = insertBounds(b.doc.sections).max
    out.push({ id: 'add-flex', group: t('Add'), label: t('Flexbox container'), hint: t('Choose a structure'), icon: Columns2, run: () => b.setPicker({ index: max, step: 'flex' }) })
    out.push({ id: 'add-grid', group: t('Add'), label: t('Grid container'), hint: t('Choose a structure'), icon: LayoutGrid, run: () => b.setPicker({ index: max, step: 'grid' }) })
    out.push({ id: 'library', group: t('Add'), label: t('Design library'), hint: t('Ready-made headers, heroes, footers…'), icon: LayoutTemplate, run: () => openLibrary({ mode: 'add' }) })
    TEMPLATES.forEach((tv) => out.push({ id: `add-${tv.kind}`, group: t('Add'), label: tv.label, hint: KINDS[tv.kind].blurb, icon: KINDS[tv.kind].icon, run: () => b.add(tv) }))
    // Every widget of the Studio panel, by its other names too; the containers are above, with their structures.
    if (b.paletteOpen)
      for (const g of offeredGroups({ template: !!hostTemplate(), shop }))
        for (const w of g.items) if (w.id !== 'flex' && w.id !== 'grid') out.push({ id: `widget-${g.title}-${w.id}`, group: t('Add'), label: w.label, hint: g.title, words: widgetWords(w.id), icon: w.icon, run: () => b.add(w.payload) })
    b.saved.forEach((c) => out.push({ id: `saved-${c.id}`, group: t('Saved by me'), label: c.name, icon: Bookmark, run: () => b.add({ kind: c.section.kind, label: c.name, section: c.section }) }))
    const act = (id: string, label: string, icon: LucideIcon, run: () => void, hint?: string, words?: string) => out.push({ id, group: t('Actions'), label, icon, run, hint, words })
    act('mode', b.mode === 'basic' ? t('Switch to Studio') : t('Switch to Simple mode'), b.mode === 'basic' ? SlidersHorizontal : Sparkles, () => b.setMode(b.mode === 'basic' ? 'studio' : 'basic'), undefined, 'mode simple studio')
    act('preview', b.preview ? t('Exit preview') : t('Preview'), Eye, () => b.setPreview(!b.preview), 'P')
    act('desktop', t('Desktop view'), Monitor, () => b.setDevice('desktop'))
    act('tablet', t('Tablet view'), Tablet, () => b.setDevice('tablet'))
    act('mobile', t('Mobile view'), Smartphone, () => b.setDevice('mobile'))
    act('undo', t('Undo'), Undo2, () => b.dispatch({ type: 'undo' }), '⌘Z')
    act('redo', t('Redo'), Redo2, () => b.dispatch({ type: 'redo' }), '⇧⌘Z')
    act('publish', t('Publish'), Rocket, b.publish, undefined, `save update ${t('save update')}`)
    act('settings', t('Page settings and SEO'), Globe, () => b.setDialog('settings'), undefined, `title description url slug seo ${t('title description address search engines')}`)
    act('globals', t('Brand color, fonts and corners'), Contrast, () => {
      b.setMode('studio')
      b.select(null)
      b.setStudioTab('globals')
    }, t('Globals'), `globals theme style color typography ${t('site style theme typography')}`)
    for (const c of b.paletteOpen ? getHost().commands?.() ?? [] : []) out.push({ ...c, id: `host-${c.id}`, group: t('Actions') })
    act('structure', t('Toggle the structure panel'), Layers, () => {
      b.setMode('studio')
      b.setStructureOpen(!b.structureOpen)
    })
    act('history', t('History: last change'), History, () => b.notify(t('Last change: {label}', { label: b.history.entries[b.history.cursor].label })))
    act('shortcuts', t('Keyboard shortcuts'), Keyboard, () => b.setDialog('shortcuts'), '?', `help hotkeys ${t('help')}`)
    // Destructive: asks first (Dialogs › ResetDialog), and Simple mode does not offer it at all.
    if (b.mode !== 'basic') act('reset', t('Empty the page and start again'), RotateCcw, () => b.setDialog('reset'))
    return out
  }, [b, shop])

  // Best matches first: a name that starts with the query stands before one that only mentions it.
  const query = q.trim()
  const score = new Map(cmds.map((c) => [c, matchScore(query, c.label, `${c.group} ${c.hint ?? ''} ${c.words ?? ''}`)]))
  const filtered = query ? cmds.filter((c) => score.get(c)).sort((x, y) => score.get(y)! - score.get(x)!) : cmds
  const groups = [...new Set(filtered.map((c) => c.group))]
  const ordered = groups.flatMap((g) => filtered.filter((c) => c.group === g))

  useEffect(() => {
    list.current?.querySelector(`[data-i="${active}"]`)?.scrollIntoView({ block: 'nearest' })
  }, [active])

  const run = (c?: Cmd) => {
    if (!c) return
    b.setPaletteOpen(false)
    window.setTimeout(c.run, 0)
  }

  return (
    <Modal open={b.paletteOpen} onClose={() => b.setPaletteOpen(false)} width={580} top>
      <div className="flex items-center gap-3 border-b border-white/[0.07] px-4">
        <Search size={17} className="text-ink-400" />
        <input
          autoFocus
          value={q}
          onChange={(e) => {
            setQ(e.target.value)
            setActive(0)
          }}
          onKeyDown={(e) => {
            if (e.key === 'ArrowDown') {
              e.preventDefault()
              setActive((a) => Math.min(ordered.length - 1, a + 1))
            } else if (e.key === 'ArrowUp') {
              e.preventDefault()
              setActive((a) => Math.max(0, a - 1))
            } else if (e.key === 'Enter') {
              e.preventDefault()
              run(ordered[active])
            } else if (e.key === 'Escape') b.setPaletteOpen(false)
          }}
          placeholder={t('Search sections, inserts or commands…')}
          className="h-14 w-full bg-transparent text-[15px] text-ink-100 outline-none placeholder:text-ink-500"
        />
        <kbd className="rounded bg-white/[0.07] px-1.5 py-0.5 font-mono text-[10.5px] text-ink-400">Esc</kbd>
      </div>
      <div ref={list} className="scroll-thin max-h-[52vh] overflow-y-auto p-2">
        {ordered.length === 0 && <div className="px-3 py-10 text-center text-[13px] text-ink-500">{t('No results for “{q}”', { q })}</div>}
        {groups.map((g) => (
          <div key={g} className="mb-1">
            <div className="px-3 pb-1 pt-2 text-[10.5px] font-semibold uppercase tracking-[.1em] text-ink-500">{g}</div>
            {filtered
              .filter((c) => c.group === g)
              .map((c) => {
                const i = ordered.indexOf(c)
                return (
                  <button
                    key={c.id}
                    type="button"
                    data-i={i}
                    onMouseMove={() => setActive(i)}
                    onClick={() => run(c)}
                    className={cn('flex h-10 w-full items-center gap-3 rounded-lg px-3 text-left transition-colors', i === active ? 'bg-accent/15 text-white' : 'text-ink-200')}
                  >
                    <c.icon size={16} strokeWidth={1.7} className={i === active ? 'text-accent-soft' : 'text-ink-400'} />
                    <span className="flex-1 truncate text-[13.5px]">{c.label}</span>
                    {c.hint && <span className="truncate text-[11.5px] text-ink-500">{c.hint}</span>}
                    {i === active && <CornerDownLeft size={13} className="text-ink-400" />}
                  </button>
                )
              })}
          </div>
        ))}
      </div>
    </Modal>
  )
}
