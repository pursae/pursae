/*
 * Published-page runtime (IIFE, no dependencies, ≤ 8 KB gzip). Loaded with `defer` only on pages whose snapshot
 * lists features. Everything is opt-in by data-wb-* attributes (contract §5); the page works without it.
 */
import { EASING_CSS, FRAMES, MOTION_DEFAULTS, hasEntrance, hasScrollFx, playOnView, reducedMotion, scrollFx, sectionTargets, type Motion, type Track } from '../motion-core'
import type { EasingId, EntranceId } from '../types'
import { osmEmbedUrl, readMapAttr } from '../mapAt'

const $$ = <T extends Element = HTMLElement>(sel: string, root: ParentNode = document) => Array.from(root.querySelectorAll<T>(sel))
const IN = 'wb-in'

/* ---------- menu: <details data-wb-menu> ---------- */
function menus() {
  const all = $$<HTMLDetailsElement>('details[data-wb-menu]')
  if (!all.length) return
  const sync = (d: HTMLDetailsElement) => d.querySelector(':scope > summary')?.setAttribute('aria-expanded', String(d.open))
  for (const d of all) {
    sync(d)
    d.addEventListener('toggle', () => sync(d))
    d.addEventListener('click', (e) => {
      if ((e.target as Element).closest('a') && d.open) d.open = false
    })
  }
  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape') return
    for (const d of all)
      if (d.open) {
        d.open = false
        d.querySelector<HTMLElement>(':scope > summary')?.focus()
      }
  })
  document.addEventListener('click', (e) => {
    for (const d of all) if (d.open && !d.contains(e.target as Node)) d.open = false
  })
}

/* ---------- acc: <details data-wb-acc>, one open per [data-wb-acc-single] group ---------- */
function accordions() {
  for (const d of $$<HTMLDetailsElement>('details[data-wb-acc]'))
    d.addEventListener('toggle', () => {
      const g = d.open && d.closest('[data-wb-acc-single]')
      if (g) for (const o of $$<HTMLDetailsElement>('details[data-wb-acc]', g)) if (o !== d) o.open = false
    })
}

/* ---------- tabs ---------- */
function tabs() {
  for (const box of $$('[data-wb-tabs]')) {
    const list = $$('[data-wb-tab]', box)
    if (!list.length) continue
    const panels = $$('[data-wb-panel]', box)
    const pick = (t: HTMLElement, focus?: boolean) => {
      for (const o of list) {
        const on = o === t
        o.setAttribute('aria-selected', String(on))
        o.tabIndex = on ? 0 : -1
      }
      for (const p of panels) p.toggleAttribute('data-wb-inactive', p.dataset.wbPanel !== t.dataset.wbTab)
      if (focus) t.focus()
    }
    const step = (d: number) => {
      const i = list.findIndex((o) => o.getAttribute('aria-selected') === 'true')
      return list[(i + d + list.length) % list.length]
    }
    list.forEach((t, i) => {
      t.addEventListener('click', () => pick(t))
      t.addEventListener('keydown', (e) => {
        const k = e.key
        const n = k === 'ArrowRight' || k === 'ArrowDown' ? step(1) : k === 'ArrowLeft' || k === 'ArrowUp' ? step(-1) : k === 'Home' ? list[0] : k === 'End' ? list[list.length - 1] : null
        if (!n) return
        e.preventDefault()
        pick(n, true)
      })
      if (i === 0 && !list.some((o) => o.getAttribute('aria-selected') === 'true')) pick(t)
    })
    const ms = Number(box.dataset.wbAutoplay)
    if (ms >= 1000 && !reducedMotion()) {
      let paused = false
      for (const [ev, v] of [['mouseenter', true], ['mouseleave', false], ['focusin', true], ['focusout', false]] as const) box.addEventListener(ev, () => (paused = v))
      setInterval(() => !paused && !document.hidden && pick(step(1)), ms)
    }
  }
}

/* ---------- dismiss ---------- */
function dismiss() {
  for (const el of $$('[data-wb-dismiss]')) {
    // A Theme Builder page has several roots (header, main, footer): the key is per document.
    const post = el.closest<HTMLElement>('[data-wb-root]')?.dataset.wbPost ?? ''
    const key = `wb-dismiss:${post}:${el.dataset.wbDismiss}`
    const host = el.closest<HTMLElement>('section') ?? el
    try {
      if (sessionStorage.getItem(key)) host.hidden = true
    } catch {
      /* storage blocked */
    }
    el.querySelector('[data-wb-dismiss-btn]')?.addEventListener('click', () => {
      host.hidden = true
      try {
        sessionStorage.setItem(key, '1')
      } catch {
        /* storage blocked */
      }
    })
  }
}

/* ---------- form ---------- */
function forms() {
  const t0 = Date.now()
  for (const f of $$<HTMLFormElement>('form[data-wb-form]')) {
    if (!f.getAttribute('action')) continue
    const status = f.querySelector<HTMLElement>('[data-wb-form-status]')
    const say = (state: string, msg: string) => {
      f.dataset.wbState = state
      if (status) status.textContent = msg
    }
    // 422 wb_form_invalid names the rejected fields (data.fields): mark them and focus the first.
    const mark = (fields?: Record<string, unknown>) => {
      for (const el of f.querySelectorAll('[data-wb-invalid]')) {
        el.removeAttribute('data-wb-invalid')
        el.removeAttribute('aria-invalid')
      }
      let first: HTMLElement | null = null
      for (const name of Object.keys(fields || {})) {
        for (const el of f.querySelectorAll<HTMLElement>(`[name="${CSS.escape(name)}"]`)) {
          el.setAttribute('aria-invalid', 'true')
          el.setAttribute('data-wb-invalid', '')
          first ??= el
        }
      }
      first?.focus()
    }
    f.addEventListener('submit', async (e) => {
      e.preventDefault()
      if (f.dataset.wbState === 'sending') return
      const t = f.querySelector<HTMLInputElement>('input[name=wb_t]')
      if (t) t.value = String(Date.now() - t0)
      say('sending', '')
      mark()
      try {
        const r = await fetch(f.action, { method: 'POST', body: new URLSearchParams(new FormData(f) as unknown as Record<string, string>), headers: { Accept: 'application/json' }, credentials: 'same-origin' })
        const j = (await r.json().catch(() => ({}))) as { ok?: boolean; message?: string; data?: { fields?: Record<string, unknown> } }
        const ok = r.ok && j.ok !== false
        say(ok ? 'sent' : 'error', j.message || (ok ? 'Thank you, your message was sent.' : 'Sorry, the message could not be sent.'))
        if (!ok) mark(j.data?.fields)
        if (ok) f.reset()
      } catch {
        say('error', 'Sorry, the message could not be sent.')
      }
    })
  }
}

/* ---------- embed: html sections report their height ---------- */
function embeds() {
  const frames = $$<HTMLIFrameElement>('iframe[data-wb-embed]')
  if (!frames.length) return
  addEventListener('message', (e) => {
    const d = e.data as { __wb?: unknown; h?: unknown }
    if (!d || typeof d.__wb !== 'string' || typeof d.h !== 'number' || !isFinite(d.h)) return
    const f = frames.find((x) => x.contentWindow === e.source && x.dataset.wbEmbed === d.__wb)
    if (f) f.style.height = `${Math.min(Math.max(Math.ceil(d.h), 40), 20000)}px`
  })
}

/* ---------- map: [data-wb-map] loads OpenStreetMap on the visitor's click (patch 0033) ---------- */
function maps() {
  for (const box of $$('[data-wb-map]')) {
    const at = readMapAttr(box.dataset.wbMap)
    const btn = box.querySelector<HTMLButtonElement>('[data-wb-map-btn]')
    if (!at || !btn) continue
    btn.addEventListener('click', () => {
      const f = document.createElement('iframe')
      f.src = osmEmbedUrl(at)
      f.title = btn.textContent?.trim() || 'Map'
      f.loading = 'lazy'
      f.referrerPolicy = 'no-referrer'
      f.style.cssText = 'position:absolute;inset:0;width:100%;height:100%;border:0;z-index:2'
      box.appendChild(f)
      btn.remove()
    })
  }
}

/* ---------- lightbox: a[data-wb-lightbox] opens its photo large (patch 0036) ---------- */
/**
 * Photos of one gallery (same data-wb-lightbox value) open in a full-window viewer: arrows and the
 * buttons go photo by photo, Esc / the backdrop / × close it and focus goes back to the photo. Styles
 * are set through the CSSOM (allowed by the admin's CSP, unlike style attributes in markup).
 */
function lightbox() {
  const links = $$<HTMLAnchorElement>('a[data-wb-lightbox]')
  if (!links.length) return
  const tr = (document.documentElement.lang || '').toLowerCase().startsWith('tr')
  // i18n-ignore: the published page picks the lightbox words from <html lang> (no t() on the site)
  const L = tr ? { close: 'Kapat', prev: 'Önceki fotoğraf', next: 'Sonraki fotoğraf', label: 'Fotoğraf' } : { close: 'Close', prev: 'Previous photo', next: 'Next photo', label: 'Photo' }
  const open = (group: HTMLAnchorElement[], start: number) => {
    let i = start
    const back = document.activeElement as HTMLElement | null
    const box = document.createElement('div')
    box.setAttribute('role', 'dialog')
    box.setAttribute('aria-modal', 'true')
    box.setAttribute('aria-label', L.label)
    box.style.cssText = 'position:fixed;inset:0;z-index:2147483000;background:rgba(10,10,12,.92);display:flex;align-items:center;justify-content:center;padding:56px 72px'
    const img = document.createElement('img')
    img.style.cssText = 'max-width:100%;max-height:100%;object-fit:contain;border-radius:6px;box-shadow:0 20px 60px rgba(0,0,0,.5)'
    const cap = document.createElement('p')
    cap.style.cssText = 'position:absolute;left:16px;right:16px;bottom:14px;margin:0;text-align:center;color:#fff;font:500 14px/1.4 system-ui,sans-serif'
    const btn = (label: string, glyph: string, css: string) => {
      const b = document.createElement('button')
      b.type = 'button'
      b.setAttribute('aria-label', label)
      b.textContent = glyph
      b.style.cssText = 'position:absolute;width:44px;height:44px;border:0;border-radius:999px;background:rgba(255,255,255,.14);color:#fff;font:400 26px/44px system-ui,sans-serif;cursor:pointer;' + css
      return b
    }
    const close = btn(L.close, '×', 'top:12px;right:12px')
    const prev = btn(L.prev, '‹', 'left:14px;top:50%;margin-top:-22px')
    const next = btn(L.next, '›', 'right:14px;top:50%;margin-top:-22px')
    const show = () => {
      const a = group[i]
      img.src = a.href
      img.alt = a.querySelector('img')?.alt ?? ''
      cap.textContent = img.alt
      prev.hidden = next.hidden = group.length < 2
    }
    const go = (d: number) => {
      i = (i + d + group.length) % group.length
      show()
    }
    const shut = () => {
      document.removeEventListener('keydown', key, true)
      box.remove()
      document.documentElement.style.overflow = ''
      back?.focus()
    }
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') shut()
      else if (e.key === 'ArrowLeft') go(-1)
      else if (e.key === 'ArrowRight') go(1)
      else if (e.key === 'Tab') {
        const f = [close, prev, next].filter((b) => !b.hidden)
        const at = f.indexOf(document.activeElement as HTMLButtonElement)
        e.preventDefault()
        f[(at + (e.shiftKey ? -1 : 1) + f.length) % f.length].focus()
      } else return
      e.stopPropagation()
    }
    close.addEventListener('click', shut)
    prev.addEventListener('click', () => go(-1))
    next.addEventListener('click', () => go(1))
    box.addEventListener('click', (e) => {
      if (e.target === box) shut()
    })
    box.append(img, cap, prev, next, close)
    show()
    document.body.appendChild(box)
    document.documentElement.style.overflow = 'hidden'
    document.addEventListener('keydown', key, true)
    close.focus()
  }
  for (const a of links)
    a.addEventListener('click', (e) => {
      if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
      e.preventDefault()
      const group = links.filter((x) => x.dataset.wbLightbox === a.dataset.wbLightbox)
      open(group, group.indexOf(a))
    })
}

/* ---------- carousel: [data-wb-carousel] slider with arrows, dots and optional autoplay (patch 0039) ---------- */
/**
 * The track is a scroll-snap strip that already works without scripts; this shows the arrows and dots
 * (hidden in the markup), keeps them in step with the scroll position, and adds the keyboard, the ARIA
 * carousel pattern and the optional autoplay (data-wb-autoplay seconds: stops on hover / focus, never
 * starts with reduced motion, and has a visible pause button).
 */
function carousel() {
  const roots = $$('[data-wb-carousel]')
  if (!roots.length) return
  const tr = (document.documentElement.lang || '').toLowerCase().startsWith('tr')
  // i18n-ignore: the published page picks the carousel words from <html lang> (no t() on the site)
  const L = tr ? { region: 'Kayan görseller', slide: 'Görsel', prev: 'Önceki görsel', next: 'Sonraki görsel', pause: 'Otomatik geçişi durdur', play: 'Otomatik geçişi başlat' } : { region: 'Carousel', slide: 'Slide', prev: 'Previous slide', next: 'Next slide', pause: 'Stop automatic slides', play: 'Start automatic slides' }
  const reduced = reducedMotion()
  for (const root of roots) {
    const track = root.querySelector<HTMLElement>('[data-wb-carousel-track]')
    const slides = track ? (Array.from(track.children) as HTMLElement[]) : []
    if (!track || !slides.length) continue
    const n = slides.length
    root.setAttribute('role', 'region')
    root.setAttribute('aria-roledescription', 'carousel')
    root.setAttribute('aria-label', root.closest('section')?.querySelector('h2')?.textContent?.trim() || L.region)
    slides.forEach((el, k) => {
      el.setAttribute('role', 'group')
      el.setAttribute('aria-roledescription', 'slide')
      el.setAttribute('aria-label', `${k + 1} / ${n}`)
    })
    const ui = root.querySelector<HTMLElement>('[data-wb-carousel-ui]')
    const prev = root.querySelector<HTMLButtonElement>('[data-wb-carousel-prev]')
    const next = root.querySelector<HTMLButtonElement>('[data-wb-carousel-next]')
    const pauseBtn = root.querySelector<HTMLButtonElement>('[data-wb-carousel-pause]')
    const dots = $$<HTMLButtonElement>('[data-wb-carousel-dot]', root)
    prev?.setAttribute('aria-label', L.prev)
    next?.setAttribute('aria-label', L.next)
    dots.forEach((d, k) => d.setAttribute('aria-label', `${L.slide} ${k + 1} / ${n}`))
    const rtl = getComputedStyle(track).direction === 'rtl' ? -1 : 1
    let cur = 0
    const mark = (i: number) => {
      cur = i
      dots.forEach((d, k) => (k === i ? d.setAttribute('aria-current', 'true') : d.removeAttribute('aria-current')))
      if (prev) prev.disabled = i === 0
      if (next) next.disabled = i === n - 1
    }
    const go = (i: number) => {
      i = Math.max(0, Math.min(n - 1, i))
      mark(i)
      const left = rtl * i * track.clientWidth
      const behavior: ScrollBehavior = reducedMotion() ? 'auto' : 'smooth'
      if (typeof track.scrollTo === 'function') track.scrollTo({ left, behavior })
      else track.scrollLeft = left
    }
    let raf = 0
    track.addEventListener(
      'scroll',
      () => {
        cancelAnimationFrame(raf)
        raf = requestAnimationFrame(() => {
          const w = track.clientWidth
          if (w > 0) {
            const i = Math.max(0, Math.min(n - 1, Math.round(Math.abs(track.scrollLeft) / w)))
            if (i !== cur) mark(i)
          }
        })
      },
      { passive: true },
    )
    prev?.addEventListener('click', () => go(cur - 1))
    next?.addEventListener('click', () => go(cur + 1))
    dots.forEach((d, k) => d.addEventListener('click', () => go(k)))
    root.addEventListener('keydown', (e) => {
      if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return
      const t = e.target as HTMLElement | null
      if (t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))) return
      e.preventDefault()
      go(cur + (e.key === 'ArrowRight' ? rtl : -rtl))
    })
    if (ui && n > 1) ui.hidden = false
    track.setAttribute('aria-live', 'polite')
    mark(0)
    // Autoplay: off unless the section asks for it; a person's choice (the pause button) wins.
    const sec = num(root.dataset.wbAutoplay, 0, 0, 60)
    if (!sec || n < 2 || !pauseBtn) continue
    let stopped = reduced
    let held = false
    let timer = 0
    const sync = () => {
      clearInterval(timer)
      timer = 0
      if (!stopped && !held) timer = window.setInterval(() => go(cur === n - 1 ? 0 : cur + 1), Math.max(2, sec) * 1000)
      track.setAttribute('aria-live', timer ? 'off' : 'polite')
      pauseBtn.setAttribute('aria-label', stopped ? L.play : L.pause)
      pauseBtn.textContent = stopped ? '\u25B6' : '\u275A\u275A'
    }
    pauseBtn.addEventListener('click', () => {
      stopped = !stopped
      sync()
    })
    const hold = (on: boolean) => () => {
      held = on
      sync()
    }
    root.addEventListener('mouseenter', hold(true))
    root.addEventListener('mouseleave', hold(false))
    root.addEventListener('focusin', hold(true))
    root.addEventListener('focusout', (e) => {
      if (!root.contains(e.relatedTarget as Node | null)) hold(false)()
    })
    sync()
  }
}

/* ---------- motion ---------- */
const num = (v: string | undefined, def: number, lo: number, hi: number) => {
  const n = Number(v)
  return v === undefined || v === '' || !isFinite(n) ? def : Math.min(hi, Math.max(lo, n))
}

/** Motion settings from data-wb-* attributes (validated: unknown values fall back to the defaults). */
function readMotion(el: HTMLElement): Motion {
  const d = el.dataset
  const entrance = (d.wbMotion ?? '') in FRAMES ? (d.wbMotion as EntranceId) : 'none'
  return {
    ...MOTION_DEFAULTS,
    entrance,
    duration: num(d.wbDur, MOTION_DEFAULTS.duration, 0, 10000),
    delay: num(d.wbDelay, 0, 0, 10000),
    easing: (d.wbEase ?? '') in EASING_CSS ? (d.wbEase as EasingId) : MOTION_DEFAULTS.easing,
    repeat: d.wbRepeat !== undefined,
    stagger: d.wbStagger !== undefined,
    staggerDelay: num(d.wbStagger, MOTION_DEFAULTS.staggerDelay, 0, 2000),
    parallax: num(d.wbParallax, 0, -100, 100),
    parallaxTarget: d.wbParallaxOn === 'content' ? 'content' : 'bg',
    scrollFade: d.wbScrollFade !== undefined,
    scrollScale: d.wbScrollScale !== undefined,
  }
}

function motion() {
  const reduced = reducedMotion()
  const targets = $$('[data-wb-motion]')
  const reveal = (el: Element) => el.classList.add(IN)
  // Element-level effects (an element with its own entrance), played on their own.
  const own = targets.filter((el) => !('wbScope' in el.dataset))
  const mine = new Set<Element>(own)
  if (reduced) {
    // No animation: everything shows at once.
    targets.forEach(reveal)
    return
  }
  for (const el of own) {
    const m = readMotion(el)
    const t: Track = { el, m, offset: 0 }
    playOnView(el, [t], m.repeat, false)
    reveal(el)
  }
  for (const root of $$('[data-wb-scope],[data-wb-parallax],[data-wb-scroll-fade],[data-wb-scroll-scale]')) {
    const m = readMotion(root)
    if (hasEntrance(m) && 'wbScope' in root.dataset) {
      const items = sectionTargets(root, m, '[data-wb-grid]', mine)
      if (items.length) playOnView(root, items, m.repeat, false)
      reveal(root)
    }
    const section = root.parentElement
    if (section && hasScrollFx(m)) scrollFx(section, root, m, '[data-wb-bg]')
  }
  // Anything left (e.g. an entrance on an element the design no longer has) is shown.
  targets.forEach(reveal)
}

function init() {
  for (const f of [menus, accordions, tabs, dismiss, forms, embeds, maps, lightbox, carousel, motion])
    try {
      f()
    } catch (e) {
      console.error('[web-builder]', e)
    }
}

if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init)
else init()
