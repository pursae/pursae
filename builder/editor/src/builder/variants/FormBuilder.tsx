import { useState, type ReactNode } from 'react'
import { ArrowDown, ArrowUp, ChevronDown, Copy, Plus, X } from 'lucide-react'
import { t } from '../i18n'
import { useB } from '../store'
import { Ctl, Panel, Select, inputCls } from '../StudioPanel'
import type { Section } from '../types'
import { Toggle, cn } from '../ui'
import { FIELD_TYPE_LABELS, FILE_ACCEPT, FORM_FIELD_LIMITS, FORM_FIELD_TYPES, hasOptions, newFormField, parseFormFields, stringifyFormFields, type FormFieldDef, type FormFieldType } from './form-fields'

/** Panels of a form section (patch 0054): the custom design's fields, and what happens after sending. */

const AREA = 'w-full resize-y rounded-[5px] border border-white/[0.08] bg-ink-850 px-2 py-1.5 text-[12px] leading-snug text-ink-100 outline-none focus:border-accent/70'
const ICON = 'grid size-6 place-items-center rounded text-ink-500 hover:text-ink-200 disabled:opacity-30'
const HINT = 'text-[11px] leading-snug text-ink-500'

function Text({ label, value, onChange, rows = 1, ph }: { label: string; value?: string; onChange: (v: string) => void; rows?: number; ph?: string }) {
  return (
    <Ctl label={label} stack>
      {rows > 1 ? (
        <textarea aria-label={label} rows={rows} value={value ?? ''} placeholder={ph} onChange={(e) => onChange(e.target.value)} className={AREA} />
      ) : (
        <input aria-label={label} value={value ?? ''} placeholder={ph} maxLength={FORM_FIELD_LIMITS.text} onChange={(e) => onChange(e.target.value)} className={cn(inputCls, 'w-full')} />
      )}
    </Ctl>
  )
}

/** One option per line; the text being typed stays as it is, the field gets the filled lines. */
function Options({ list, onChange }: { list: string[]; onChange: (v: string[]) => void }) {
  const [text, setText] = useState(list.join('\n'))
  return (
    <Text
      label={t('Options, one per line')}
      rows={4}
      value={text}
      onChange={(v) => {
        setText(v)
        onChange([...new Set(v.split('\n').map((x) => x.trim().slice(0, FORM_FIELD_LIMITS.text)).filter(Boolean))].slice(0, FORM_FIELD_LIMITS.options))
      }}
    />
  )
}

function Num({ label, value, onChange }: { label: string; value?: number; onChange: (v: number | undefined) => void }) {
  return (
    <Ctl label={label}>
      <input type="number" step="any" aria-label={label} value={value ?? ''} onChange={(e) => onChange(Number.isFinite(e.target.valueAsNumber) ? e.target.valueAsNumber : undefined)} className={cn(inputCls, 'w-[90px]')} />
    </Ctl>
  )
}

function Condition({ f, earlier, put }: { f: FormFieldDef; earlier: FormFieldDef[]; put: (p: Partial<FormFieldDef>) => void }) {
  if (!earlier.length) return null
  const c = f.if
  const src = earlier.find((x) => x.id === c?.field)
  return (
    <>
      <Ctl label={t('Show')}>
        <Select value={c?.field ?? ''} onChange={(v) => put({ if: v ? { field: v, op: 'filled' } : undefined })} options={[{ value: '', label: t('Always') }, ...earlier.map((x) => ({ value: x.id, label: t('Depends on: {v}', { v: x.label || x.id }) }))]} />
      </Ctl>
      {c && (
        <>
          <Ctl label={t('When its value')}>
            <Select
              value={c.op}
              onChange={(op) => put({ if: { field: c.field, op, ...(op === 'filled' ? {} : { value: c.value ?? src?.options?.[0] ?? '' }) } })}
              options={[
                { value: 'filled', label: t('is filled in') },
                { value: 'is', label: t('is') },
                { value: 'not', label: t('is not') },
              ]}
            />
          </Ctl>
          {c.op !== 'filled' &&
            (src?.options?.length ? (
              <Ctl label={t('Value')}>
                <Select value={c.value ?? ''} onChange={(value) => put({ if: { ...c, value } })} options={src.options.map((o) => ({ value: o, label: o }))} />
              </Ctl>
            ) : (
              <Text label={t('Value')} value={c.value} onChange={(value) => put({ if: { ...c, value } })} />
            ))}
        </>
      )}
    </>
  )
}

function FieldCard({ f, i, list, save, open, setOpen }: { f: FormFieldDef; i: number; list: FormFieldDef[]; save: (l: FormFieldDef[]) => void; open: boolean; setOpen: (v: boolean) => void }) {
  const put = (p: Partial<FormFieldDef>) => save(list.map((x) => (x.id === f.id ? { ...x, ...p } : x)))
  const swap = (j: number) => save(list.map((x, k) => (k === i ? list[j] : k === j ? list[i] : x)))
  const box = f.type === 'consent' || f.type === 'optin'
  let extra: ReactNode = null
  if (hasOptions(f.type)) extra = <Options list={f.options ?? []} onChange={(options) => put({ options })} />
  else if (f.type === 'file') extra = <Text label={t('Allowed file types')} value={f.accept} ph={FILE_ACCEPT} onChange={(accept) => put({ accept })} />
  else if (f.type === 'number')
    extra = (
      <>
        <Num label={t('Smallest value')} value={f.min} onChange={(min) => put({ min })} />
        <Num label={t('Largest value')} value={f.max} onChange={(max) => put({ max })} />
      </>
    )
  return (
    <div className="rounded-[6px] border border-white/[0.08]" data-wb-form-field-card={f.id}>
      <div className="flex items-center gap-1 pl-2.5 pr-1">
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="flex h-9 min-w-0 flex-1 items-center gap-2 text-left text-[12px] font-medium text-ink-200">
          <ChevronDown size={12} className={cn('shrink-0 text-ink-500 transition-transform', !open && '-rotate-90')} />
          <span className="truncate">{f.label || FIELD_TYPE_LABELS[f.type]}</span>
          {f.required && <span className="text-red-300">*</span>}
        </button>
        <button type="button" aria-label={t('Move up')} disabled={!i} onClick={() => swap(i - 1)} className={ICON}><ArrowUp size={12} /></button>
        <button type="button" aria-label={t('Move down')} disabled={i === list.length - 1} onClick={() => swap(i + 1)} className={ICON}><ArrowDown size={12} /></button>
        <button
          type="button"
          aria-label={t('Duplicate')}
          disabled={list.length >= FORM_FIELD_LIMITS.fields}
          onClick={() => save([...list.slice(0, i + 1), { ...f, id: newFormField(f.type, list).id }, ...list.slice(i + 1)])}
          className={ICON}
        >
          <Copy size={11} />
        </button>
        <button type="button" aria-label={t('Remove')} onClick={() => save(list.filter((x) => x.id !== f.id))} className={ICON}><X size={12} /></button>
      </div>
      {open && (
        <div className="space-y-2.5 border-t border-white/[0.07] p-2.5">
          <Ctl label={t('Type')}>
            <Select value={f.type} onChange={(type: FormFieldType) => put({ type, options: hasOptions(type) ? (f.options ?? newFormField(type, []).options) : undefined })} options={FORM_FIELD_TYPES.map((v) => ({ value: v, label: FIELD_TYPE_LABELS[v] }))} />
          </Ctl>
          <Text label={t('Label')} value={f.label} onChange={(label) => put({ label })} rows={box ? 2 : 1} />
          {!box && !['file', 'radio', 'checkbox', 'date'].includes(f.type) && <Text label={t('Hint inside the field')} value={f.ph} onChange={(ph) => put({ ph })} />}
          <Text label={t('Help text')} value={f.help} onChange={(help) => put({ help })} />
          {extra}
          <Ctl label={t('Required')}>
            <Toggle on={!!f.required} label={t('Required')} onChange={(required) => put({ required })} />
          </Ctl>
          <Ctl label={t('Half width')}>
            <Toggle on={!!f.half} label={t('Half width')} onChange={(half) => put({ half })} />
          </Ctl>
          <Text label={t('Error message')} value={f.error} ph={t('The general message')} onChange={(error) => put({ error })} />
          <Condition f={f} earlier={list.slice(0, i).filter((x) => x.type !== 'file')} put={put} />
        </div>
      )}
    </div>
  )
}

function Fields({ s }: { s: Section }) {
  const b = useB()
  const [open, setOpen] = useState('')
  const [type, setType] = useState<FormFieldType>('text')
  const list = parseFormFields(s.content.formFields)
  const save = (l: FormFieldDef[]) => b.dispatch({ type: 'content', id: s.id, key: 'formFields', value: stringifyFormFields(l), label: t('Form fields changed') })
  const add = () => {
    const f = newFormField(type, list)
    save([...list, f])
    setOpen(f.id)
  }
  return (
    <Panel title={t('Form fields ({count})', { count: list.length })}>
      {list.map((f, i) => (
        <FieldCard key={f.id} f={f} i={i} list={list} save={save} open={open === f.id} setOpen={(v) => setOpen(v ? f.id : '')} />
      ))}
      {!list.some((f) => f.type === 'email') && <p className={HINT}>{t('Without an email field you cannot reply to the visitor from the notification.')}</p>}
      {list.some((f) => f.type === 'file') && <p className={HINT}>{t('Files are attached to the notification email and not kept on the site. At most 8 MB per message.')}</p>}
      {list.length < FORM_FIELD_LIMITS.fields && (
        <div className="flex items-center gap-2">
          <Select value={type} onChange={setType} options={FORM_FIELD_TYPES.map((v) => ({ value: v, label: FIELD_TYPE_LABELS[v] }))} />
          <button type="button" onClick={add} className="flex h-7 flex-1 items-center justify-center gap-1.5 rounded-[5px] bg-accent text-[12px] font-medium text-white hover:brightness-110">
            <Plus size={13} /> {t('Add field')}
          </button>
        </div>
      )}
    </Panel>
  )
}

function AfterSending({ s }: { s: Section }) {
  const b = useB()
  const put = (key: string, label: string) => (value: string) => b.dispatch({ type: 'content', id: s.id, key, value, label: t('{label} changed', { label }) })
  const row = (key: string, label: string, ph?: string) => <Text label={label} value={s.content[key]} ph={ph} onChange={put(key, label)} />
  return (
    <Panel title={t('After sending')} open={false}>
      <p className={HINT}>{t('Empty fields follow Settings › Web Builder.')}</p>
      {row('formTo', t('Send to'), 'name@example.com')}
      {row('formCc', t('Copy to'))}
      {row('formSuccess', t('Success message'))}
      {row('formError', t('Failure message'))}
      {row('formRedirect', t('Page to open'), '/thank-you/')}
      {row('formProduct', t('Product to pay for (ID)'))}
      <p className={HINT}>{t('With Pursae Commerce on, the visitor continues to the checkout with this product in the cart.')}</p>
      <Ctl label={t('Mailing list')}>
        <Select
          value={s.content.formList ?? ''}
          onChange={put('formList', t('Mailing list'))}
          options={[
            { value: '', label: t('Do not add') },
            { value: 'mailchimp', label: 'Mailchimp' },
            { value: 'brevo', label: 'Brevo' },
            { value: 'mailerlite', label: 'MailerLite' },
            { value: 'hubspot', label: 'HubSpot' },
          ]}
        />
      </Ctl>
      {!!s.content.formList && <p className={HINT}>{t('The API key is set in Settings › Web Builder. If the form has a newsletter sign-up box, only visitors who tick it are added.')}</p>}
    </Panel>
  )
}

export function FormPanels({ s }: { s: Section }) {
  if (s.kind !== 'form') return null
  return (
    <>
      {s.content.variant === 'custom' && <Fields s={s} />}
      <AfterSending s={s} />
    </>
  )
}
