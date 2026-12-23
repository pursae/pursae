import { t } from '../i18n'

/**
 * Fields of the custom form design (patch 0054): `content.formFields` holds them as JSON. The server
 * reads the same value (internal/webbuilder/form_fields.go) to validate what visitors send, so the
 * names, limits and the reading rules here and there must stay the same.
 */
export const FORM_FIELD_TYPES = ['text', 'email', 'tel', 'url', 'number', 'date', 'textarea', 'select', 'radio', 'checkbox', 'consent', 'optin', 'file'] as const
export type FormFieldType = (typeof FORM_FIELD_TYPES)[number]
export const FORM_FIELD_LIMITS = { fields: 40, options: 60, text: 300 } as const

export interface FormFieldDef {
  /** [a-z0-9_], unique; the input is called `id` when that is a standard name, else field_<id>. */
  id: string
  type: FormFieldType
  label: string
  ph?: string
  help?: string
  required?: boolean
  options?: string[]
  /** Half of the row on wide screens. */
  half?: boolean
  min?: number
  max?: number
  /** file: allowed extensions ("pdf, jpg"); '' = the usual documents and pictures. */
  accept?: string
  /** Shown instead of the general message when the value is missing or wrong. */
  error?: string
  /** Shown and sent only while an earlier field matches. */
  if?: { field: string; op: 'is' | 'not' | 'filled'; value?: string }
}

const STANDARD = new Set(['name', 'email', 'phone', 'message', 'date', 'choice', 'company', 'subject'])
const ID = /^[a-z0-9_]{1,34}$/
export const FILE_ACCEPT = 'pdf, doc, docx, odt, xls, xlsx, txt, csv, jpg, jpeg, png, gif, webp'
/** All files of one message together (FormFilesMax). */
export const FORM_FILES_MB = 8
export const hasOptions = (type: FormFieldType) => type === 'select' || type === 'radio' || type === 'checkbox'
export const inputName = (id: string) => (STANDARD.has(id) ? id : `field_${id}`)
export const acceptAttr = (v?: string) =>
  (v?.trim() || FILE_ACCEPT)
    .split(',')
    .map((x) => x.trim().replace(/^\./, '').toLowerCase())
    .filter((x) => /^[a-z0-9]{1,8}$/.test(x))
    .map((x) => `.${x}`)
    .join(',')

const str = (v: unknown) => (typeof v === 'string' ? v.slice(0, FORM_FIELD_LIMITS.text) : '')
const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : undefined)

export function parseFormFields(json: string | undefined): FormFieldDef[] {
  let raw: unknown
  try {
    raw = JSON.parse(json || '[]')
  } catch {
    return []
  }
  if (!Array.isArray(raw)) return []
  const out: FormFieldDef[] = []
  for (const r of raw.slice(0, FORM_FIELD_LIMITS.fields) as Record<string, unknown>[]) {
    if (!r || typeof r !== 'object' || typeof r.id !== 'string' || !ID.test(r.id) || out.some((f) => f.id === r.id)) continue
    if (!FORM_FIELD_TYPES.includes(r.type as FormFieldType)) continue
    const f: FormFieldDef = { id: r.id, type: r.type as FormFieldType, label: str(r.label) }
    for (const k of ['ph', 'help', 'error', 'accept'] as const) if (str(r[k])) f[k] = str(r[k])
    for (const k of ['required', 'half'] as const) if (r[k] === true) f[k] = true
    for (const k of ['min', 'max'] as const) if (num(r[k]) !== undefined) f[k] = num(r[k])
    if (hasOptions(f.type)) f.options = (Array.isArray(r.options) ? r.options : []).map(str).filter(Boolean).slice(0, FORM_FIELD_LIMITS.options)
    const c = r.if as Record<string, unknown> | undefined
    if (c && typeof c === 'object' && typeof c.field === 'string' && out.some((x) => x.id === c.field && x.type !== 'file') && (c.op === 'is' || c.op === 'not' || c.op === 'filled')) {
      f.if = { field: c.field, op: c.op, ...(c.op === 'filled' ? {} : { value: str(c.value) }) }
    }
    out.push(f)
  }
  return out
}

/** Keeps options that are still being typed (empty lines) out of the stored value's way. */
export const stringifyFormFields = (list: FormFieldDef[]) => JSON.stringify(list)

export const FIELD_TYPE_LABELS: Record<FormFieldType, string> = {
  text: t('Text'),
  email: t('Email'),
  tel: t('Phone'),
  url: t('Web address'),
  number: t('Number'),
  date: t('Date'),
  textarea: t('Long text'),
  select: t('Drop-down list'),
  radio: t('One choice'),
  checkbox: t('Several choices'),
  consent: t('Consent box'),
  optin: t('Newsletter sign-up box'),
  file: t('File upload'),
}

/** A new field of `type`, with an id no other field has (the standard name when it is free). */
export function newFormField(type: FormFieldType, list: FormFieldDef[]): FormFieldDef {
  const base = { email: 'email', tel: 'phone', textarea: 'message', date: 'date' }[type as string] ?? type
  let id = base
  for (let n = 2; list.some((f) => f.id === id); n++) id = `${base}_${n}`
  const f: FormFieldDef = { id, type, label: FIELD_TYPE_LABELS[type] }
  if (hasOptions(type)) f.options = [t('Option {v}', { v: 1 }), t('Option {v}', { v: 2 })]
  if (type === 'consent') Object.assign(f, { label: t('I agree that my details are used to answer me.'), required: true })
  if (type === 'optin') f.label = t('Send me news and offers by email.')
  return f
}

export const defaultFormFields = () =>
  stringifyFormFields([
    { id: 'name', type: 'text', label: t('Your name'), required: true, half: true },
    { id: 'email', type: 'email', label: t('Email'), required: true, half: true },
    { id: 'message', type: 'textarea', label: t('Your message'), required: true },
  ])
