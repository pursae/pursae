import { useState, type ReactNode } from 'react'
import { ArrowDown, ArrowUp, ImageIcon, Plus, X } from 'lucide-react'
import { getHost } from '../host'
import { t } from '../i18n'
import { useB } from '../store'
import { Ctl, Panel, Select, inputCls } from '../StudioPanel'
import type { DynRow, DynSettings, DynWidget } from '../types'
import { cn } from '../ui'
import { SHARE } from './content'
import { DYN_DEFS } from './model'
import { ICON_KEYS } from '../icons'

/** Settings of the content widgets (patch 0053). */

const AREA = 'w-full resize-y rounded-[5px] border border-white/[0.08] bg-ink-850 px-2 py-1.5 text-[12px] leading-snug text-ink-100 outline-none focus:border-accent/70'
const ICON = 'grid size-6 place-items-center rounded text-ink-500 hover:text-ink-200 disabled:opacity-30'

function Field({ label, value, max, rows, onChange }: { label: string; value: string | undefined; max: number; rows?: number; onChange: (v: string) => void }) {
  return (
    <Ctl label={label} stack>
      <textarea aria-label={label} rows={rows ?? 1} value={value ?? ''} maxLength={max} onChange={(e) => onChange(e.target.value)} className={AREA} />
    </Ctl>
  )
}

function Num({ label, value, onChange, min, max, step }: { label: string; value: number | undefined; onChange: (v: number) => void; min?: number; max?: number; step?: number }) {
  return (
    <Ctl label={label}>
      <input type="number" aria-label={label} value={value ?? ''} min={min} max={max} step={step ?? 'any'} onChange={(e) => Number.isFinite(e.target.valueAsNumber) && onChange(e.target.valueAsNumber)} className={cn(inputCls, 'w-[90px]')} />
    </Ctl>
  )
}

function Rows({ d, set, name, photo, text, link, fixed }: { d: DynSettings; set: (p: Partial<DynSettings>, key?: string) => void; name: (i: number) => string; photo?: boolean; text?: boolean; link?: boolean; fixed?: number }) {
  const b = useB()
  const media = getHost().media
  const [busy, setBusy] = useState(false)
  const rows: DynRow[] = fixed ? Array.from({ length: fixed }, (_, i) => d.rows?.[i] ?? {}) : (d.rows ?? [])
  const put = (i: number, patch: DynRow, key?: string) => set({ rows: rows.map((r, j) => (j === i ? { ...r, ...patch } : r)) }, key && `row-${i}-${key}`)
  const swap = (i: number, j: number) => set({ rows: rows.map((r, k) => (k === i ? rows[j] : k === j ? rows[i] : r)) })
  const pick = (i: number) => {
    setBusy(true)
    media.pick!('image')
      .then((a) => a?.url && put(i, { image: a.url }))
      .catch((e: unknown) => b.notify(e instanceof Error && e.message ? e.message : t('The photo could not be uploaded')))
      .finally(() => setBusy(false))
  }
  let add: ReactNode = null
  if (!fixed && rows.length < 50)
    add = (
      <button type="button" onClick={() => set({ rows: [...rows, { title: name(rows.length) }] })} className="flex h-8 w-full items-center justify-center gap-1.5 rounded-[5px] border border-dashed border-white/15 text-[12px] text-ink-300 hover:border-accent/60">
        <Plus size={13} /> {t('Add')}
      </button>
    )
  return (
    <>
      {rows.map((r, i) => (
        <div key={i} className="space-y-2 rounded-[6px] border border-white/[0.08] p-2.5">
          <div className="flex items-center justify-between text-[11.5px] font-medium text-ink-300">
            {name(i)}
            {!fixed && (
              <span className="flex">
                <button type="button" aria-label={t('Move up')} disabled={!i} onClick={() => swap(i, i - 1)} className={ICON}><ArrowUp size={12} /></button>
                <button type="button" aria-label={t('Move down')} disabled={i === rows.length - 1} onClick={() => swap(i, i + 1)} className={ICON}><ArrowDown size={12} /></button>
                <button type="button" aria-label={t('Remove')} onClick={() => set({ rows: rows.filter((_, j) => j !== i) })} className={ICON}><X size={12} /></button>
              </span>
            )}
          </div>
          <Field label={t('Title')} value={r.title} max={300} onChange={(v) => put(i, { title: v }, 't')} />
          {text && <Field label={t('Text')} value={r.text} max={1000} rows={2} onChange={(v) => put(i, { text: v }, 'x')} />}
          {link && <Field label={t('Link')} value={r.href} max={2000} onChange={(v) => put(i, { href: v.trim() }, 'h')} />}
          {photo && (
            <>
              <Field label={t('Image URL')} value={r.image} max={2000} onChange={(v) => put(i, { image: v.trim() }, 'i')} />
              {media.pick && (
                <button type="button" disabled={busy} onClick={() => pick(i)} className="flex h-8 w-full items-center justify-center gap-1.5 rounded-[5px] border border-white/15 text-[12px] text-ink-300 hover:border-accent/60">
                  <ImageIcon size={13} /> {t('Choose from the Media Library')}
                </button>
              )}
            </>
          )}
        </div>
      ))}
      {add}
    </>
  )
}

export function ContentPanel({ w, d, set }: { w: DynWidget; d: DynSettings; set: (patch: Partial<DynSettings>, key?: string) => void }) {
  const text = (label: string, rows?: number) => <Field label={label} value={d.text} max={300} rows={rows} onChange={(v) => set({ text: v }, 'text')} />
  const unit = (
    <Ctl label={t('Text after')}>
      <input aria-label={t('Text after')} value={d.accent ?? ''} maxLength={20} onChange={(e) => set({ accent: e.target.value }, 'accent')} className={cn(inputCls, 'w-[90px]')} />
    </Ctl>
  )
  const ratio = <Num label={t('Width / height')} value={d.ratio} min={0.2} max={5} step={0.1} onChange={(v) => v >= 0.2 && v <= 5 && set({ ratio: v }, 'ratio')} />
  const tag = (def: 'h2' | 'h3') => (
    <Ctl label={t('HTML tag')}>
      <Select value={d.tag ?? def} w={90} onChange={(v) => set({ tag: v })} options={(['h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'p', 'div'] as const).map((v) => ({ value: v, label: v.toUpperCase() }))} />
    </Ctl>
  )
  const nets = d.networks ?? []
  return (
    <Panel title={DYN_DEFS[w].label}>
      {w === 'dual-heading' && (
        <>
          {text(t('Text'), 2)}
          <Field label={t('Highlighted text')} value={d.accent} max={300} rows={2} onChange={(v) => set({ accent: v }, 'accent')} />
          <Field label={t('Subtitle')} value={d.sub} max={1000} rows={2} onChange={(v) => set({ sub: v }, 'sub')} />
          {tag('h2')}
        </>
      )}
      {w === 'dual-button' && <Rows d={d} set={set} fixed={2} link name={(i) => t('Button {n}', { n: i + 1 })} />}
      {w === 'team' && (
        <>
          <Rows d={d} set={set} photo text link name={(i) => t('Team member {n}', { n: i + 1 })} />
          {tag('h3')}
        </>
      )}
      {w === 'counter' && (
        <>
          <Num label={t('Number')} value={d.value} onChange={(v) => set({ value: v }, 'value')} />
          <Ctl label={t('Thousands separator')}>
            <Select value={d.sep ?? ','} w={110} onChange={(v) => set({ sep: v })} options={[{ value: ',', label: '1,000' }, { value: '.', label: '1.000' }, { value: ' ', label: '1 000' }, { value: '', label: '1000' }]} />
          </Ctl>
          {unit}
          {text(t('Label'))}
        </>
      )}
      {(w === 'circle-progress' || w === 'star-rating') && (
        <>
          <Num label={t('Value')} value={d.value} min={0} onChange={(v) => set({ value: v }, 'value')} />
          <Num label={t('Highest value')} value={d.max} min={1} max={w === 'star-rating' ? 10 : undefined} onChange={(v) => v > 0 && set({ max: v }, 'max')} />
          {w === 'circle-progress' && unit}
          {text(t('Label'))}
        </>
      )}
      {w === 'social-share' && (
        <>
          {text(t('Label'))}
          <div className="grid grid-cols-2 gap-1.5">
            {Object.entries(SHARE).map(([id, n]) => (
              <label key={id} className="flex items-center gap-2 text-[12px] text-ink-300">
                <input type="checkbox" checked={nets.includes(id)} onChange={(e) => set({ networks: e.target.checked ? [...nets, id] : nets.filter((x) => x !== id) })} />
                {n.name}
              </label>
            ))}
          </div>
        </>
      )}
      {w === 'before-after' && (
        <>
          <Rows d={d} set={set} fixed={2} photo name={(i) => (i ? t('After') : t('Before'))} />
          {ratio}
        </>
      )}
      {w === 'flip-box' && (
        <>
          <Rows d={d} set={set} fixed={2} photo text link name={(i) => (i ? t('Back side') : t('Front side'))} />
          {ratio}
        </>
      )}
      {w === 'icon-box' && (
        <>
          <Ctl label={t('Icon')}>
            <input aria-label={t('Icon')} list="wb-icon-names" value={d.icon ?? ''} maxLength={2000} placeholder={t('Name or image URL')} onChange={(e) => set({ icon: e.target.value.trim() }, 'icon')} className={cn(inputCls, 'w-[150px]')} />
            <datalist id="wb-icon-names">
              {ICON_KEYS.map((k) => (
                <option key={k} value={k} />
              ))}
            </datalist>
          </Ctl>
          <Ctl label={t('On hover')}>
            <Select value={d.hover ?? 'none'} w={120} onChange={(v) => set({ hover: v })} options={[{ value: 'none', label: t('None') }, { value: 'lift', label: t('Lift') }, { value: 'border', label: t('Border color') }, { value: 'fill', label: t('Fill with color') }]} />
          </Ctl>
          <Rows d={d} set={set} fixed={1} text link name={() => t('Text')} />
          {tag('h3')}
        </>
      )}
      {w === 'toggle' && <Rows d={d} set={set} text name={(i) => t('Question {n}', { n: i + 1 })} />}
      {(w === 'logo-carousel' || w === 'content-carousel') && (
        <>
          <Num label={t('Visible at once')} value={d.columns} min={1} max={6} step={1} onChange={(v) => v >= 1 && v <= 6 && set({ columns: Math.round(v) }, 'columns')} />
          <Num label={t('Moves every (seconds)')} value={d.autoplay} min={0} max={60} step={1} onChange={(v) => v >= 0 && v <= 60 && set({ autoplay: Math.round(v) }, 'autoplay')} />
          <Rows d={d} set={set} photo text={w === 'content-carousel'} link name={(i) => (w === 'logo-carousel' ? t('Logo {n}', { n: i + 1 }) : t('Slide {n}', { n: i + 1 }))} />
          {w === 'content-carousel' && tag('h3')}
        </>
      )}
      {w === 'toc' && (
        <>
          {text(t('Title'))}
          <Ctl label={t('Deepest heading')}>
            <Select value={String(d.max ?? 3)} w={90} onChange={(v) => set({ max: Number(v) })} options={['2', '3', '4'].map((v) => ({ value: v, label: `H${v}` }))} />
          </Ctl>
        </>
      )}
      {w === 'data-table' && (
        <>
          {text(t('Caption'))}
          <Field label={t('Rows')} value={d.table} max={20000} rows={8} onChange={(v) => set({ table: v }, 'table')} />
          <p className="text-[11px] leading-relaxed text-ink-500">{t('One line per row, cells separated by |. The first line is the heading.')}</p>
        </>
      )}
    </Panel>
  )
}
