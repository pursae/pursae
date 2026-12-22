import { createElement, useEffect, useState, type CSSProperties, type ReactNode } from 'react'
import { Braces, Puzzle } from 'lucide-react'
import { getHost } from '../host'
import { t } from '../i18n'
import type { DynSettings } from '../types'
import type { DynMode } from './ctx'
import { cleanHtml } from './format'

/*
 * The custom field widget and the plugin widget (patch 0052). A custom field prints the post.field*
 * placeholders with data-wb-field; a plugin widget prints plugin.widget with data-wb-item, and the
 * server renders it from the stored doc's settings for every request.
 */

type P = Record<string, unknown>

export const FIELD_RE = /^[A-Za-z0-9_-]{1,64}$/
const PRIMARY: CSSProperties = { background: 'var(--btn-bg)', color: 'var(--btn-fg)', borderRadius: 'var(--r-btn)' }
const BUTTON = 'inline-flex h-11 items-center justify-center px-5 text-[14.5px] font-semibold'

function Note({ icon, children }: { icon: ReactNode; children: ReactNode }) {
  return (
    <p className="flex items-center gap-2 p-4 text-[14px]" style={{ border: '1.5px dashed var(--line)', borderRadius: 'var(--r-card)', color: 'var(--muted)' }}>
      {icon}
      {children}
    </p>
  )
}

export function CustomField({ m, d, editing }: { m: DynMode; d: DynSettings; editing: boolean }) {
  const name = d.field ?? ''
  if (!FIELD_RE.test(name)) return editing ? <Note icon={<Braces size={16} aria-hidden />}>{t('Choose a custom field')}</Note> : null
  const as = d.as ?? 'text'
  const f = m.post?.fields?.find((x) => x.name === name)
  const slot = as === 'html' ? 'post.field-html' : as === 'text' ? 'post.field' : 'post.field-url'
  const value = as === 'html' ? f?.html : as === 'text' ? f?.text : f?.url
  const ref: P = m.ph ? { 'data-wb-field': name } : {}
  const prefix = d.prefix ? `${d.prefix} ` : ''
  const suffix = d.suffix ? ` ${d.suffix}` : ''
  const empty = (d.empty ?? '').slice(0, 200)

  const body = (p: P) => {
    if (as === 'html') return <div {...p} {...(m.ph ? { 'data-wb-slot': slot } : { dangerouslySetInnerHTML: { __html: cleanHtml(value ?? '') } })} />
    if (as === 'image') {
      const src: P = m.ph ? { ...ref, 'data-wb-slot': slot } : { src: value }
      return (
        <div {...p}>
          <img alt={d.prefix ?? ''} loading="lazy" className="block w-full object-cover" {...src} style={{ borderRadius: 'inherit', aspectRatio: d.ratio || undefined }} />
        </div>
      )
    }
    if (as === 'link' || as === 'button') {
      const href: P = m.ph ? { ...ref, 'data-wb-slot': slot } : { href: value }
      const label = d.button ? d.button : m.ph ? <span {...ref} data-wb-slot="post.field" /> : f?.text || value
      return (
        <p {...p}>
          <a {...href} className={as === 'button' ? BUTTON : 'underline underline-offset-4'} style={as === 'button' ? PRIMARY : undefined}>
            {label}
          </a>
        </p>
      )
    }
    const tag = d.tag && /^(h[1-6]|p|div|span)$/.test(d.tag) ? d.tag : 'p'
    return createElement(tag, p, prefix, <span key="v" {...(m.ph ? { ...ref, 'data-wb-slot': slot } : { children: value })} />, suffix)
  }

  if (m.ph) {
    return (
      <>
        {body({ ...ref, 'data-wb-if': slot })}
        {empty && (
          <p {...ref} data-wb-if-not={slot}>
            {empty}
          </p>
        )}
      </>
    )
  }
  if (value) return body({})
  if (empty) return <p>{empty}</p>
  return editing ? <Note icon={<Braces size={16} aria-hidden />}>{t('{name} is empty here', { name: f?.label || name })}</Note> : null
}

/** A plugin's widget. In the editor its HTML comes from the server, drawn again when a setting changes. */
export function PluginWidget({ m, d, itemId, editing }: { m: DynMode; d: DynSettings; itemId: string; editing: boolean }) {
  const type = d.plugin ?? ''
  const settings = JSON.stringify(d.settings ?? {})
  const [state, setState] = useState<{ html: string; failed: boolean }>({ html: '', failed: false })
  const live = m.live
  useEffect(() => {
    const draw = getHost().renderPluginWidget
    if (live || !type || !draw) return
    const ac = new AbortController()
    const timer = window.setTimeout(() => {
      draw(type, JSON.parse(settings) as Record<string, unknown>, ac.signal).then(
        (html) => !ac.signal.aborted && setState({ html: cleanHtml(html), failed: false }),
        () => !ac.signal.aborted && setState({ html: '', failed: true }),
      )
    }, 250)
    return () => {
      window.clearTimeout(timer)
      ac.abort()
    }
  }, [live, type, settings])
  if (m.ph) return <div data-wb-slot="plugin.widget" data-wb-item={itemId} />
  const info = getHost().pluginWidgets?.find((p) => p.type === type)
  if (state.html)
    return (
      <>
        {info?.styles?.map((href) => <link key={href} rel="stylesheet" href={href} precedence="default" />)}
        <div dangerouslySetInnerHTML={{ __html: state.html }} />
      </>
    )
  if (!editing) return null
  const title = info?.title
  return (
    <Note icon={<Puzzle size={16} aria-hidden />}>
      {!type ? t('Choose a plugin widget') : !title ? t('The plugin of this widget is not active: {type}', { type }) : state.failed ? t('{name} could not be drawn', { name: title }) : title}
    </Note>
  )
}
