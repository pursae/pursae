// @vitest-environment jsdom
/** The custom form design (patch 0054): stored fields, and the published form. */
import { describe, expect, it } from 'vitest'
import { createVariantSection } from '@/builder/variants/index'
import { KINDS } from '@/builder/data'
import { acceptAttr, defaultFormFields, newFormField, parseFormFields, stringifyFormFields } from '@/builder/variants/form-fields'

describe('form fields', () => {
  it('drops what the server would drop', () => {
    const list = parseFormFields(
      JSON.stringify([
        { id: 'a', type: 'select', label: 'A', options: ['x', '', 3] },
        { id: 'a', type: 'text' },
        { id: 'B c', type: 'text' },
        { id: 'z', type: 'script' },
        { id: 'b', type: 'text', if: { field: 'a', op: 'is', value: 'x' } },
        { id: 'c', type: 'text', if: { field: 'later', op: 'filled' } },
        null,
      ]),
    )
    expect(list.map((f) => f.id)).toEqual(['a', 'b', 'c'])
    expect(list[0].options).toEqual(['x'])
    expect(list[1].if).toEqual({ field: 'a', op: 'is', value: 'x' })
    expect(list[2].if).toBeUndefined()
    expect(parseFormFields('{')).toEqual([])
    expect(parseFormFields(stringifyFormFields(list))).toEqual(list)
  })

  it('gives new fields free ids, the standard name first', () => {
    const list = parseFormFields(defaultFormFields())
    expect(list.map((f) => f.id)).toEqual(['name', 'email', 'message'])
    expect(newFormField('email', list).id).toBe('email_2')
    expect(newFormField('tel', list).id).toBe('phone')
    expect(acceptAttr('.PDF, a/b, jpg')).toBe('.pdf,.jpg')
  })

  it('stores the fields of a new custom form, without a plain field in the panels', () => {
    const s = createVariantSection('form', 'custom')
    expect(parseFormFields(s.content.formFields)).toHaveLength(3)
    expect(KINDS.form.fields.some((f) => f.key === 'formFields')).toBe(false)
  })
})
