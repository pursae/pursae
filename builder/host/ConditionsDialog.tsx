/**
 * "Display Conditions" dialog of template mode (contract §11.3), light and square (Round B):
 *
 * - "Where should this design show?": picture cards (where.ts PLACES), each with a mini site map
 *   of the views it reaches; a card that needs one page or post asks for it below.
 * - The rules as one plain sentence, and the site map of the chosen rules.
 * - Conflicts drawn on the same map (where another published template competes) with a one-click
 *   "show this one there" (priority above theirs).
 * - Advanced (closed unless the rules are custom): Include / Exclude rows with the scope cascade
 *   of conditions.ts, ids searched in core wp/v2 collections, and the priority.
 *
 * Saving sends PUT templates/{id}/conditions through the TemplateController; opened by the
 * conditions-first publish step its primary button saves and then publishes.
 */
import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { CONDITION_LIMITS, type SiteBoot, type TemplateConflict } from './contract'
import {
  emptyRow,
  groupOptions,
  idSource,
  needsId,
  parseRule,
  ruleLabel,
  rowsToRules,
  subOptions,
  targetOptions,
  updateRow,
  clampPriority,
  hasInclude,
  type ConditionGroup,
  type ConditionMode,
  type ConditionRow,
  type Option,
} from './conditions'
import { FIELD_LIGHT as FIELD, IdPicker } from './IdPicker'
import { t } from './i18n'
import { itemTitle, type RestClient } from './rest'
import { typeLabel, type DialogMode, type SaveResult } from './template'
import type { TemplateType } from './contract'
import { coverage, mapNodes, matchPlace, nodeLabel, overlap, placeRules, placesFor, summary, takeOverRules, type Coverage, type Node, type Place } from './where'

export interface ConditionsDialogProps {
  rest: RestClient
  site: Pick<SiteBoot, 'postTypes' | 'taxonomies'>
  type: TemplateType
  mode: DialogMode
  conditions: string[]
  priority: number
  conflicts: TemplateConflict[] | null
  save(conditions: string[], priority: number): Promise<SaveResult>
  onClose(saved: boolean): void
  /** Template title for the heading. */
  title?: string
}

const rowsOf = (rules: string[]) => rules.map(parseRule).filter((r): r is ConditionRow => r !== null)

function Select({ value, options, onChange, name }: { value: string; options: Option[]; onChange(v: string): void; name: string }) {
  return (
    <select value={value} aria-label={name} onChange={(e) => onChange(e.target.value)} className={FIELD + ' min-w-0 max-w-[190px] pr-6'}>
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  )
}

/** Tiny page drawing of one site map node. */
function NodeTile({ n, reach, tone, small }: { n: Node; reach: 'all' | 'some' | 'none'; tone: 'accent' | 'amber'; small?: boolean }) {
  const on = tone === 'accent' ? '#3d63f5' : '#dba617'
  const style =
    reach === 'all'
      ? { background: on, borderColor: on }
      : reach === 'some'
        ? { backgroundImage: `repeating-linear-gradient(135deg, ${on}55 0 4px, transparent 4px 8px)`, borderColor: on }
        : { background: '#f0f0f1', borderColor: '#dcdcde' }
  return (
    <div className="flex min-w-0 flex-col items-center gap-1" data-node={n} data-reach={reach}>
      <div className={'grid place-items-center border ' + (small ? 'h-6 w-8' : 'h-10 w-14')} style={style}>
        <div className={'flex flex-col gap-[2px] ' + (small ? 'w-4' : 'w-7')}>
          <span className="h-[2px] w-full" style={{ background: reach === 'all' ? '#fff' : '#a7aaad' }} />
          <span className="h-[2px] w-3/4" style={{ background: reach === 'all' ? '#ffffffb0' : '#c3c4c7' }} />
          {!small && <span className="h-[2px] w-1/2" style={{ background: reach === 'all' ? '#ffffffb0' : '#c3c4c7' }} />}
        </div>
      </div>
      {!small && <span className={'max-w-[76px] truncate text-center text-[11px] leading-tight ' + (reach === 'none' ? 'text-[#8c8f94]' : 'text-[#1d2327]')}>{nodeLabel(n)}</span>}
    </div>
  )
}

/** The mini site map: the front page on top, the other kinds of views below it. */
function WhereMap({ cov, nodes, tone = 'accent', small }: { cov: Coverage; nodes: Node[]; tone?: 'accent' | 'amber'; small?: boolean }) {
  const [top, ...rest] = nodes
  return (
    <div className="flex flex-col items-center gap-1.5" aria-hidden="true">
      {top && <NodeTile n={top} reach={cov[top]} tone={tone} small={small} />}
      <div className={'flex flex-wrap justify-center ' + (small ? 'gap-1' : 'gap-2.5')}>
        {rest.map((n) => (
          <NodeTile key={n} n={n} reach={cov[n]} tone={tone} small={small} />
        ))}
      </div>
    </div>
  )
}

export function ConditionsDialog({ rest, site, type, mode, conditions, priority, conflicts, save, onClose, title }: ConditionsDialogProps) {
  const [rows, setRows] = useState<ConditionRow[]>(() => rowsOf(conditions))
  const [prio, setPrio] = useState(String(priority))
  const [errors, setErrors] = useState<SaveResult['errors']>({})
  const [message, setMessage] = useState('')
  const [busy, setBusy] = useState(false)
  const places = useMemo(() => placesFor(type), [type])
  const initial = useMemo(() => matchPlace(type, conditions), [])
  // The card the user picked that still waits for its page or post.
  const [pending, setPending] = useState<Place | null>(null)
  const [advanced, setAdvanced] = useState(() => conditions.length > 0 && !initial)
  const first = useRef<HTMLButtonElement>(null)

  useEffect(() => first.current?.focus(), [])

  // Titles of the ids already in the rules (one request each, only where a search route exists).
  useEffect(() => {
    const ctl = new AbortController()
    rows.forEach((row, i) => {
      const col = row.id && !row.idLabel ? idSource(site, row) : null
      if (!col) return
      void itemTitle(rest, col, Number(row.id), ctl.signal).then((label) => {
        if (!label) return
        setRows((rs) => rs.map((r, j) => (j === i && r.id === row.id && !r.idLabel ? { ...r, idLabel: label } : r)))
      })
    })
    return () => ctl.abort()
    // Only for the rules the dialog opened with.
  }, [])

  const groups = useMemo(groupOptions, [])
  const modes: Option[] = useMemo(() => [{ value: 'include', label: t('Include') }, { value: 'exclude', label: t('Exclude') }], [])

  const change = (i: number, patch: Partial<ConditionRow>) => {
    setRows((rs) => rs.map((r, j) => (j === i ? updateRow(r, patch) : r)))
    setPending(null)
    setErrors((e) => {
      const { [i]: _, ...rest } = e
      void _
      return rest
    })
  }
  const add = () => {
    setPending(null)
    setRows((rs) => (rs.length >= CONDITION_LIMITS.maxConditions ? rs : [...rs, emptyRow(rs.length ? 'exclude' : 'include')]))
  }
  const remove = (i: number) => {
    setRows((rs) => rs.filter((_, j) => j !== i))
    setErrors({})
  }

  const rules = rowsToRules(rows).rules
  const current = pending ? { place: pending } : matchPlace(type, rules)
  const choose = (p: Place) => {
    setErrors({})
    const r = placeRules(p)
    if (r) {
      setPending(null)
      setRows(rowsOf(r))
    } else setPending(p)
  }
  const pickItem = (p: Place, id: string, label?: string) => {
    const r = placeRules(p, id)
    if (!r) return
    setPending(null)
    setRows(rowsOf(r).map((x) => ({ ...x, idLabel: label })))
  }
  const labels = Object.fromEntries(rows.filter((r) => r.id && r.idLabel).map((r) => [r.id, r.idLabel as string]))
  const cov = coverage(rules)
  const hasStore = site.postTypes.some((p) => p.slug === 'product')
  // The server found these conflicts; the map shows where they overlap as far as where.ts can tell.
  const others = (conflicts ?? []).map((c) => ({ c, where: overlap(cov, coverage(c.conditions)) }))
  const nodes = mapNodes(hasStore, cov, ...others.map((x) => coverage(x.c.conditions)))
  // The priority only breaks a tie between rules of the same specificity: the other template's more
  // specific rules (where ours reaches too) are added to ours first, so ours wins there.
  const showFirst = () => {
    const top = Math.max(...(conflicts ?? []).map((c) => c.priority))
    const extra = [...new Set((conflicts ?? []).flatMap((c) => takeOverRules(rules, c.conditions)))]
    if (extra.length) {
      setPending(null)
      setRows((rs) => [...rs, ...extra.map((r) => parseRule(r)).filter((x): x is ConditionRow => !!x)].slice(0, CONDITION_LIMITS.maxConditions))
    }
    setPrio(String(clampPriority(top + 1)))
  }

  const submit = async () => {
    if (pending) {
      setMessage(pending.pick === 'posts' ? t('Choose the post first.') : t('Choose the page first.'))
      return
    }
    const { rules, errors: local } = rowsToRules(rows)
    const p = Number(prio)
    const bad: SaveResult['errors'] = { ...local }
    if (!/^-?\d+$/.test(prio.trim()) || clampPriority(p) !== p) bad.priority = t('Use a whole number from {min} to {max}.', { min: CONDITION_LIMITS.priorityMin, max: CONDITION_LIMITS.priorityMax })
    setErrors(bad)
    setMessage('')
    if (Object.keys(bad).length) {
      setAdvanced(true)
      return
    }
    setBusy(true)
    const r = await save(rules, p)
    setBusy(false)
    if (r.ok) {
      onClose(true)
      return
    }
    // Server indexes count the saved (deduplicated) rules; map them back to rows.
    const mapped: SaveResult['errors'] = {}
    for (const [k, v] of Object.entries(r.errors)) {
      if (k === 'priority') mapped.priority = v
      else {
        const rule = rules[Number(k)]
        const row = rows.findIndex((x) => rowsToRules([x]).rules[0] === rule)
        mapped[row >= 0 ? row : Number(k)] = v
      }
    }
    setErrors(mapped)
    if (Object.keys(mapped).length) setAdvanced(true)
    setMessage(r.message)
  }

  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Escape' && !busy) {
      e.stopPropagation()
      onClose(false)
    }
  }

  const noInclude = !hasInclude(rules)
  const primary = mode === 'publish' ? t('Save and publish') : t('Save and close')

  return (
    <div className="fixed inset-0 z-[90] flex items-center justify-center bg-black/55 p-6 backdrop-blur-[2px]" onMouseDown={() => !busy && onClose(false)}>
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="wb-cond-title"
        aria-describedby="wb-cond-desc"
        onKeyDown={onKey}
        onMouseDown={(e) => e.stopPropagation()}
        className="flex max-h-[88vh] w-[min(820px,100%)] flex-col overflow-hidden border border-[#c3c4c7] bg-white text-[#1d2327] shadow-[0_40px_120px_-20px_rgba(0,0,0,.6)]"
      >
        <div className="flex items-start gap-3 border-b border-[#dcdcde] px-6 py-4">
          <div className="min-w-0 flex-1">
            <h2 id="wb-cond-title" className="text-[17px] font-semibold">
              {t('Where should this design show?')}
              <span className="ml-2 bg-accent/10 px-2 py-px align-middle text-[11px] font-medium text-accent">{typeLabel(type)}</span>
            </h2>
            <p id="wb-cond-desc" className="mt-1 text-[13px] leading-snug text-[#50575e]">
              {title ? t('Choose where “{title}” is used on the site.', { title }) : t('Choose where this template is used on the site.')} {t('The blue parts of the little site map are where it shows.')}
            </p>
          </div>
          <button type="button" onClick={() => onClose(false)} disabled={busy} aria-label={t('Close')} className="grid size-8 shrink-0 place-items-center text-[18px] text-[#50575e] hover:bg-[#f0f0f1] hover:text-[#1d2327]">
            ×
          </button>
        </div>

        <div className="scroll-thin min-h-0 flex-1 overflow-y-auto px-6 py-5">
          {places.length > 0 && (
            <div role="radiogroup" aria-label={t('Where should this design show?')} className="grid grid-cols-[repeat(auto-fill,minmax(176px,1fr))] gap-2.5">
              {places.map((p, i) => {
                const on = current?.place.id === p.id
                return (
                  <button
                    key={p.id}
                    ref={i === 0 ? first : undefined}
                    type="button"
                    role="radio"
                    aria-checked={on}
                    data-place={p.id}
                    onClick={() => choose(p)}
                    className={'flex flex-col items-stretch gap-2.5 border-2 p-3 text-left transition-colors ' + (on ? 'border-accent bg-accent/[0.06]' : 'border-[#dcdcde] bg-white hover:border-[#a7aaad]')}
                  >
                    <div className="flex justify-center bg-[#f6f7f7] py-2.5">
                      <WhereMap cov={coverage(placeRules(p, '1') ?? p.rules)} nodes={mapNodes(hasStore, coverage(p.rules))} small />
                    </div>
                    <span className="text-[13.5px] font-semibold leading-tight">{p.title}</span>
                    <span className="text-[12px] leading-snug text-[#50575e]">{p.text}</span>
                  </button>
                )
              })}
            </div>
          )}

          {current?.place.pick && (
            <div className="mt-3 flex flex-wrap items-center gap-2 border border-[#dcdcde] bg-[#f6f7f7] px-3 py-2.5">
              <span className="text-[13px] font-medium">{current.place.pick === 'posts' ? t('Which post?') : t('Which page?')}</span>
              <IdPicker
                rest={rest}
                light
                collection={current.place.pick}
                id={current.id ?? ''}
                label={current.id ? labels[current.id] : undefined}
                name={current.place.pick === 'posts' ? t('Which post?') : t('Which page?')}
                onChange={(id, label) => pickItem(current.place, id, label)}
              />
            </div>
          )}

          <div className="mt-4 flex flex-wrap items-center gap-5 border border-[#dcdcde] px-4 py-3.5" data-where-summary="">
            <WhereMap cov={pending ? coverage(placeRules(pending, '1') ?? []) : cov} nodes={nodes} />
            <div className="min-w-[220px] flex-1">
              <p className="text-[11px] font-semibold uppercase tracking-[.06em] text-[#646970]">{current ? t('Your choice') : t('Custom rules')}</p>
              <p className="mt-1 text-[14px] leading-snug" role="status">
                {pending ? (pending.pick === 'posts' ? t('Choose the post above.') : t('Choose the page above.')) : summary(site, rules, labels, type)}
              </p>
            </div>
          </div>

          {others.length > 0 && (
            <div role="status" className="mt-4 border border-[#dba617] bg-[#fcf9e8] px-4 py-3.5 text-[13px]">
              <p className="font-semibold">{t('Another design wants the same place')}</p>
              <ul className="mt-2.5 flex flex-col gap-3">
                {others.map(({ c, where }) => (
                  <li key={c.id} className="flex flex-wrap items-center gap-4">
                    {where.length > 0 && <WhereMap cov={Object.fromEntries(nodes.map((n) => [n, where.includes(n) ? 'all' : 'none'])) as Coverage} nodes={nodes} tone="amber" small />}
                    <div className="min-w-[200px] flex-1">
                      <p>
                        {where.length > 0
                          ? t('“{title}” can also show on: {where}.', { title: c.title || t('(no title)'), where: where.map(nodeLabel).join(', ') })
                          : t('“{title}” can show on some of the same views.', { title: c.title || t('(no title)') })}{' '}
                        <a href={c.editUrl} target="_blank" rel="noopener noreferrer" className="text-accent underline underline-offset-2">
                          {t('Open it')}
                        </a>
                      </p>
                      <p className="mt-0.5 text-[12px] text-[#646970]">
                        {t('Priority {n}', { n: c.priority })} · {c.conditions.map((r) => ruleLabel(site, r)).join(', ')}
                      </p>
                    </div>
                  </li>
                ))}
              </ul>
              <p className="mt-2.5 text-[12.5px] text-[#50575e]">{t('On each view the most specific rule decides which template is used.')}</p>
              <button type="button" onClick={showFirst} className="mt-2.5 h-8 border border-[#dba617] bg-white px-3 text-[12.5px] font-medium hover:bg-[#fff8e1]">
                {t('Show this design there instead')}
              </button>
            </div>
          )}

          {noInclude && rows.length > 0 && <p className="mt-3 text-[12.5px] text-[#996800]">{t('Without an Include rule the template is not shown anywhere.')}</p>}

          <details open={advanced} onToggle={(e) => setAdvanced((e.target as HTMLDetailsElement).open)} className="mt-4 border-t border-[#dcdcde] pt-3">
            <summary className="cursor-pointer select-none text-[13px] font-medium text-[#3c434a]">{t('Advanced: include, exclude and priority')}</summary>
            <p className="mt-2 text-[12.5px] leading-snug text-[#646970]">
              {t('Include rules add views, Exclude rules take them out again. Among templates that match a view, the most specific rule wins; on a tie, the higher priority.')}
            </p>
            {rows.length === 0 ? (
              <p className="mt-2.5 border border-dashed border-[#c3c4c7] px-4 py-5 text-center text-[13px] text-[#646970]">{t('No conditions yet: the template is not shown anywhere.')}</p>
            ) : (
              <ul className="mt-2.5 flex flex-col gap-2" aria-label={t('Conditions')}>
                {rows.map((row, i) => {
                  const subs = subOptions(site, row.group, row.sub)
                  const targets = targetOptions(site, row, row.target)
                  const err = errors[i]
                  return (
                    <li key={i} className={'wb-cond-row border bg-[#f6f7f7] p-2 ' + (err ? 'border-red-500/60' : 'border-[#dcdcde]')}>
                      <div className="flex flex-wrap items-center gap-1.5">
                        <Select name={t('Include or exclude')} value={row.mode} options={modes} onChange={(v) => change(i, { mode: v as ConditionMode })} />
                        <Select name={t('Where')} value={row.group} options={groups} onChange={(v) => change(i, { group: v as ConditionGroup })} />
                        {subs.length > 0 && <Select name={t('Which')} value={row.sub} options={subs} onChange={(v) => change(i, { sub: v })} />}
                        {targets.length > 0 && <Select name={t('Narrow down')} value={row.target} options={targets} onChange={(v) => change(i, { target: v })} />}
                        {needsId(row) && targets.length > 0 && (
                          <IdPicker rest={rest} light collection={idSource(site, row)} id={row.id} label={row.idLabel} name={t('Item')} invalid={!!err} onChange={(id, label) => change(i, { id, idLabel: label })} />
                        )}
                        <button type="button" onClick={() => remove(i)} aria-label={t('Remove condition')} className="ml-auto grid size-8 shrink-0 place-items-center text-[#646970] hover:bg-white hover:text-red-600">
                          ×
                        </button>
                      </div>
                      {err && (
                        <p role="alert" className="mt-1.5 px-1 text-[12px] text-red-700">
                          {err}
                        </p>
                      )}
                    </li>
                  )
                })}
              </ul>
            )}
            <button
              type="button"
              ref={places.length ? undefined : first}
              onClick={add}
              disabled={rows.length >= CONDITION_LIMITS.maxConditions}
              className="mt-3 inline-flex h-8 items-center border border-[#c3c4c7] bg-white px-3 text-[12.5px] font-medium text-[#1d2327] hover:border-accent disabled:opacity-50"
            >
              + {t('Add condition')}
            </button>

            <div className="mt-4 flex flex-wrap items-center gap-2 border-t border-[#dcdcde] pt-4">
              <label htmlFor="wb-cond-priority" className="text-[12.5px] font-medium">
                {t('Priority')}
              </label>
              <input
                id="wb-cond-priority"
                type="number"
                min={CONDITION_LIMITS.priorityMin}
                max={CONDITION_LIMITS.priorityMax}
                step={1}
                value={prio}
                aria-invalid={!!errors.priority || undefined}
                onChange={(e) => setPrio(e.target.value)}
                className={FIELD + ' w-20' + (errors.priority ? ' border-red-500' : '')}
              />
              <span className="text-[12px] text-[#646970]">{t('Used only when two templates match a view equally well; the higher number wins.')}</span>
              {errors.priority && (
                <p role="alert" className="w-full text-[12px] text-red-700">
                  {errors.priority}
                </p>
              )}
            </div>
          </details>
        </div>

        <div className="flex items-center gap-3 border-t border-[#dcdcde] bg-[#f6f7f7] px-6 py-3">
          <span role="alert" className="min-w-0 flex-1 text-[12.5px] text-red-700">
            {message}
          </span>
          <button type="button" onClick={() => onClose(false)} disabled={busy} className="h-9 px-4 text-[13px] font-medium text-[#50575e] hover:text-[#1d2327]">
            {t('Cancel')}
          </button>
          <button type="button" onClick={() => void submit()} disabled={busy} className="h-9 bg-accent px-4 text-[13px] font-semibold text-white disabled:opacity-50">
            {busy ? t('Saving…') : primary}
          </button>
        </div>
      </div>
    </div>
  )
}
