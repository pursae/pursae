import { fieldLabel } from './data'
import type { DocState, Section } from './types'
import { t, tMatch } from './i18n'

export type HistoryKind = 'open' | 'text' | 'color' | 'style' | 'add' | 'remove' | 'move' | 'visibility' | 'layout' | 'site' | 'ai'

export interface HistoryInfo {
  title: string
  context?: string
  kind: HistoryKind
}

/** Style / box / background keys grouped under one human-readable noun. */
const NOUNS: [string, string[]][] = [
  [t('Color'), ['color', 'titleColor', 'iconColor', 'iconColors', 'borderColor', 'decorColor', 'palette']],
  [t('Background'), ['bg', 'type', 'gradFrom', 'gradTo', 'gradAngle', 'image', 'overlay', 'bgImage', 'bgSize', 'bgPos']],
  [t('Font size'), ['fontSize', 'titleSize', 'bodySize']],
  [t('Font weight'), ['fontWeight', 'titleWeight']],
  [t('Typeface'), ['font', 'fontPair']],
  [t('Text format'), ['transform', 'italic', 'underline', 'list']],
  [t('Line height'), ['lineHeight']],
  [t('Letter spacing'), ['letterSpacing']],
  [t('Margin'), ['margin', 'mt', 'mb']],
  [t('Padding'), ['padding', 'pad']],
  [t('Gap'), ['gapX', 'gapY']],
  [t('Alignment'), ['align', 'justify', 'wrap']],
  [t('Direction'), ['direction', 'stackMobile']],
  [t('Size'), ['width', 'widthUnit', 'maxWidth', 'maxWidthUnit', 'height', 'heightUnit', 'minHeight', 'minHeightUnit', 'contentWidth', 'fit']],
  [t('Corner radius'), ['radius', 'corners']],
  [t('Border'), ['border', 'borderStyle', 'borderWidth']],
  [t('Shadow'), ['shadow']],
  [t('Opacity'), ['opacity']],
  [t('Animation'), ['anim']],
  [t('Visibility'), ['hideOn']],
  [t('Custom CSS'), ['css', 'cssId']],
  [t('Decor'), ['decor', 'decorSvg', 'decorOpacity', 'decorScale', 'decorX', 'decorY', 'decorRotate', 'decorAnim']],
  [t('Shape divider'), ['shapeTop', 'shapeBottom', 'shapeColor', 'shapeHeight', 'shapeFlip']],
  [t('Number of columns'), ['cols', 'colsT', 'colsM', 'gridCols', 'gridRows']],
  [t('Layer order'), ['zIndex']],
  [t('Brand color'), ['brand']],
]
const NOUN_OF = new Map(NOUNS.flatMap(([noun, keys]) => keys.map((k) => [k, noun] as const)))

const GENERIC = new Set([t('Style changed'), t('Element style changed'), t('Container setting changed'), t('Background changed'), t('Cell setting changed'), t('Grid setting changed'), t('Site style changed')])

type Obj = Record<string, unknown> | undefined

function changedKeys(a: Obj, b: Obj): string[] {
  if (a === b) return []
  const keys = new Set([...Object.keys(a ?? {}), ...Object.keys(b ?? {})])
  return [...keys].filter((k) => JSON.stringify(a?.[k]) !== JSON.stringify(b?.[k]))
}

function nounFor(keys: string[]): string | null {
  const nouns = new Set(keys.map((k) => NOUN_OF.get(k) ?? '?'))
  if (nouns.size !== 1 || nouns.has('?')) return null
  return [...nouns][0]
}

function elName(s: Section, el: string): string | null {
  const name = fieldLabel(s, el)
  return name && name !== el ? name : null
}

/** What changed inside one section: style keys and the element they belong to. */
function sectionDiff(p: Section, n: Section) {
  const keys = [
    ...changedKeys(p.style as unknown as Obj, n.style as unknown as Obj),
    ...changedKeys(p.box as unknown as Obj, n.box as unknown as Obj),
    ...changedKeys(p.bg as Obj, n.bg as Obj),
    ...changedKeys(p.grid as Obj, n.grid as Obj),
  ]
  const els = changedKeys(p.els as Obj, n.els as Obj)
  for (const el of els) keys.push(...changedKeys(p.els?.[el] as Obj, n.els?.[el] as Obj))
  const items = p.items !== n.items
  if (items) {
    const before = new Map(p.items.map((i) => [i.id, i]))
    for (const it of n.items) {
      const old = before.get(it.id)
      if (old && old !== it) keys.push(...changedKeys(old.box as Obj, it.box as Obj))
    }
  }
  return { keys, els, textChanged: p.content !== n.content || items }
}

/** Labels are built with t(), so their kind words are looked up in the same language. */
const has = (label: string, words: string[]) => words.some((w) => label.includes(w))
const kindFromLabel = (label: string): HistoryKind =>
  /^AI/i.test(label) || has(label, [t('clone')])
    ? 'ai'
    : has(label, [t('added'), t('duplicated'), t('pasted'), t('installed')])
      ? 'add'
      : has(label, [t('deleted'), t('emptied'), t('cleared')])
        ? 'remove'
        : has(label, [t('moved')])
          ? 'move'
          : has(label, [t('hidden'), t('shown')])
            ? 'visibility'
            : has(label, [t('Structure'), t('Grid'), t('Layout'), t('Cell')])
              ? 'layout'
              : has(label, [t('edited'), t('name')])
                ? 'text'
                : 'style'

/** Human-readable description of a history entry (in the UI language), derived by diffing it against the previous one. */
export function describeEntry(prev: DocState | undefined, next: DocState, label: string): HistoryInfo {
  if (!prev) return { title: label, kind: 'open' }

  const before = new Map(prev.sections.map((s) => [s.id, s]))
  const nextIds = new Set(next.sections.map((s) => s.id))
  const added = next.sections.filter((s) => !before.has(s.id))
  const removed = prev.sections.filter((s) => !nextIds.has(s.id))
  const changed = next.sections.filter((s) => before.has(s.id) && before.get(s.id) !== s)

  if (prev.site !== next.site && !added.length && !removed.length && !changed.length) {
    const noun = nounFor(changedKeys(prev.site as unknown as Obj, next.site as unknown as Obj))
    return { title: noun && GENERIC.has(label) ? t('{noun} changed', { noun }) : label, context: t('Site-wide'), kind: noun === t('Brand color') ? 'color' : 'site' }
  }

  if (added.length === 1 && !removed.length && tMatch(label, '{name} added')?.name.startsWith(added[0].name)) {
    return { title: t('Section added'), context: added[0].name, kind: 'add' }
  }
  if (label === t('Section duplicated') && added.length === 1) return { title: label, context: tMatch(added[0].name, '{name} (copy)')?.name ?? added[0].name, kind: 'add' }
  if (label === t('Section deleted') && removed.length === 1) return { title: label, context: removed[0].name, kind: 'remove' }

  if (changed.length !== 1 || added.length || removed.length) return { title: label, kind: kindFromLabel(label) }

  const s = changed[0]
  const p = before.get(s.id)!
  if (label === t('Section moved') || label === t('Section hidden') || label === t('Section shown')) return { title: label, context: s.name, kind: kindFromLabel(label) }

  const d = sectionDiff(p, s)
  const where = d.els.length === 1 ? elName(s, d.els[0]) : null
  const context = where ? `${s.name} / ${where}` : s.name

  const edited = tMatch(label, '{v} edited')
  if (edited && d.textChanged && !d.keys.length) {
    return { title: t('Text edited'), context: `${s.name} / ${edited.v}`, kind: 'text' }
  }
  if (GENERIC.has(label)) {
    const noun = nounFor(d.keys)
    if (noun) return { title: t('{noun} changed', { noun }), context, kind: noun === t('Color') || noun === t('Background') ? 'color' : 'style' }
  }
  return { title: label, context, kind: kindFromLabel(label) }
}
