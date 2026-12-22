/** Patch 0052: the custom field widget and the widgets of plugins. */
import { describe, expect, it } from 'vitest'
import { createLayout, initialDoc } from '@/builder/data'
import { pluginDefaults, pluginWidgetEntries } from '@/builder/dynamic/model'
import { renderStatic } from '@/builder/live/renderStatic'
import type { DocState, DynSettings, DynWidget } from '@/builder/types'

function render(title: DynWidget, dyn: DynSettings): string {
  const g = createLayout('grid', 'g2x2')
  g.items = [{ id: 'c_1', title, text: '', dyn }]
  const doc = { ...initialDoc, sections: [g] } as unknown as DocState
  return renderStatic(doc, { postId: 1, formAction: () => '', siteUrl: 'https://x.test' }).html
}

const info = {
  type: 'ui-demo/badge',
  plugin: 'ui-demo',
  title: 'Badge',
  description: '',
  icon: '',
  controls: [
    { id: 'text', label: 'Text', type: 'text', default: 'Hi' },
    { id: 'big', label: 'Big', type: 'checkbox', default: false },
    { id: 'none', label: 'None', type: 'text' },
  ],
}

describe('custom field widget', () => {
  it('publishes the text placeholder with a condition and a fallback', () => {
    const html = render('custom-field', { field: 'price', as: 'text', tag: 'h3', prefix: 'From', suffix: 'EUR', empty: 'Ask us' })
    expect(html).toMatch(/<h3[^>]*data-wb-if="post\.field"/)
    expect(html).toContain('data-wb-slot="post.field"')
    expect(html).toMatch(/data-wb-if-not="post\.field"[^>]*>Ask us/)
    // The conditions are evaluated with the arguments of their own element.
    for (const el of html.match(/<[^>]*data-wb-(?:if|if-not|slot)="post\.field"[^>]*>/g) ?? []) expect(el).toContain('data-wb-field="price"')
  })

  it('publishes image, link and formatted values through their own slots', () => {
    expect(render('custom-field', { field: 'photo', as: 'image' })).toMatch(/<img[^>]*data-wb-slot="post\.field-url"/)
    expect(render('custom-field', { field: 'site', as: 'button', button: 'Visit' })).toMatch(/<a[^>]*data-wb-slot="post\.field-url"[^>]*>Visit/)
    expect(render('custom-field', { field: 'body', as: 'html' })).toContain('data-wb-slot="post.field-html"')
  })

  it('prints nothing without a valid field name', () => {
    expect(render('custom-field', {})).not.toContain('data-wb-field')
    expect(render('custom-field', { field: 'a"b' })).not.toContain('data-wb-field')
  })
})

describe('plugin widgets', () => {
  it('list with their declared defaults', () => {
    expect(pluginDefaults(info)).toEqual({ text: 'Hi', big: false })
    const [e] = pluginWidgetEntries([info])
    expect(e.label).toBe('Badge')
    expect(e.payload.cell).toBe('plugin-widget')
    expect(e.payload.dyn).toEqual({ plugin: 'ui-demo/badge', settings: { text: 'Hi', big: false } })
  })

  it('publish a placeholder bound to the stored cell, never the settings', () => {
    const html = render('plugin-widget', { plugin: 'ui-demo/badge', settings: { text: 'secret' } })
    expect(html).toContain('data-wb-slot="plugin.widget"')
    expect(html).toContain('data-wb-item="c_1"')
    expect(html).not.toContain('secret')
  })
})
