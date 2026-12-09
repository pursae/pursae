// @vitest-environment jsdom
/** Patch 0039: the slider (carousel) design, its markup on the site, the Slider block and the runtime. */
import { describe, expect, it, vi } from 'vitest'
import { WIDGET_GROUPS, createSection, initialDoc } from '@/builder/data'
import { renderStatic } from '@/builder/live/renderStatic'
import type { DocState, Section } from '@/builder/types'
import { applyVariant, findVariant } from '@/builder/variants'
import { carouselAutoplay } from '@/builder/variants/features'

const docOf = (sections: Section[]): DocState => ({ ...initialDoc, sections }) as unknown as DocState
const render = (s: Section) => renderStatic(docOf([s]), { postId: 1, formAction: () => '', siteUrl: 'https://x.test' })
const slider = (content: Record<string, string> = {}) => {
  const s = applyVariant(createSection('features'), 'carousel')
  s.content = { ...s.content, ...content }
  return s
}

describe('slider design', () => {
  it('is a features design whose cards take a photo, autoplay off', () => {
    const v = findVariant('features', 'carousel')
    expect(v?.itemImages).toBe(true)
    expect(slider().content.autoplay).toBe('')
  })

  it('publishes a scroll-snap track, one slide per item, hidden controls, and asks for the runtime', () => {
    const s = slider()
    s.items = s.items.map((i, n) => (n === 0 ? { ...i, image: 'https://example.test/a.jpg' } : i))
    const out = render(s)
    expect(out.html).toContain(`data-wb-carousel="${s.id}"`)
    expect(out.html).toContain('src="https://example.test/a.jpg"')
    expect(out.html.match(/data-wb-carousel-dot="/g)?.length).toBe(s.items.length)
    const doc = new DOMParser().parseFromString(out.html, 'text/html')
    expect(doc.querySelector('[data-wb-carousel-track]')?.children.length).toBe(s.items.length)
    expect(doc.querySelector('[data-wb-carousel-ui]')?.hasAttribute('hidden')).toBe(true)
    expect(out.html).not.toContain('data-wb-autoplay')
    expect(out.html).not.toContain('data-wb-carousel-pause')
    expect(out.html).not.toMatch(/opacity:\s*0[;"]/)
    expect(out.features).toContain('media')
  })

  it('autoplay: a number of seconds turns it on, with a pause button; anything else leaves it off', () => {
    expect(carouselAutoplay('')).toBe(0)
    expect(carouselAutoplay('abc')).toBe(0)
    expect(carouselAutoplay('0')).toBe(0)
    expect(carouselAutoplay('1')).toBe(2)
    expect(carouselAutoplay('5,4')).toBe(5)
    expect(carouselAutoplay('500')).toBe(60)
    const html = render(slider({ autoplay: '4' })).html
    expect(html).toContain('data-wb-autoplay="4"')
    expect(html).toContain('data-wb-carousel-pause')
  })

  it('the Slider ready block adds five slides', () => {
    const w = WIDGET_GROUPS.flatMap((g) => g.items).find((x) => x.id === 'slider')
    expect(w?.payload.variant).toBe('carousel')
    expect(w?.payload.items?.length).toBe(5)
  })
})

describe('carousel runtime', () => {
  it('shows the controls, labels the slides and moves with arrows, dots and keys', async () => {
    const s = slider()
    document.documentElement.lang = 'en'
    document.body.innerHTML = render(s).html
    const root = document.querySelector<HTMLElement>('[data-wb-carousel]')!
    const track = root.querySelector<HTMLElement>('[data-wb-carousel-track]')!
    const scrolls: number[] = []
    track.scrollTo = ((o: ScrollToOptions) => void scrolls.push(o.left ?? 0)) as typeof track.scrollTo
    vi.resetModules()
    await import('@/builder/live/runtime')
    const n = s.items.length
    const ui = root.querySelector<HTMLElement>('[data-wb-carousel-ui]')!
    const prev = root.querySelector<HTMLButtonElement>('[data-wb-carousel-prev]')!
    const next = root.querySelector<HTMLButtonElement>('[data-wb-carousel-next]')!
    const dots = [...root.querySelectorAll<HTMLButtonElement>('[data-wb-carousel-dot]')]
    const at = () => dots.findIndex((d) => d.getAttribute('aria-current') === 'true')

    expect(ui.hidden).toBe(false)
    expect(root.getAttribute('role')).toBe('region')
    expect(root.getAttribute('aria-roledescription')).toBe('carousel')
    expect(track.children[1].getAttribute('role')).toBe('group')
    expect(track.children[1].getAttribute('aria-label')).toBe(`2 / ${n}`)
    expect(prev.getAttribute('aria-label')).toBe('Previous slide')
    expect(at()).toBe(0)
    expect(prev.disabled).toBe(true)

    next.click()
    expect(at()).toBe(1)
    expect(prev.disabled).toBe(false)
    dots[n - 1].click()
    expect(at()).toBe(n - 1)
    expect(next.disabled).toBe(true)
    root.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }))
    expect(at()).toBe(n - 2)
    expect(scrolls.length).toBe(3)
  })

  it('autoplay advances, waits while the pointer is over it, and the pause button stops it', async () => {
    vi.useFakeTimers()
    try {
      document.documentElement.lang = 'tr'
      document.body.innerHTML = render(slider({ autoplay: '3' })).html
      const root = document.querySelector<HTMLElement>('[data-wb-carousel]')!
      root.querySelector<HTMLElement>('[data-wb-carousel-track]')!.scrollTo = (() => {}) as HTMLElement['scrollTo']
      vi.resetModules()
      await import('@/builder/live/runtime')
      const dots = [...root.querySelectorAll('[data-wb-carousel-dot]')]
      const at = () => dots.findIndex((d) => d.getAttribute('aria-current') === 'true')
      const pause = root.querySelector<HTMLButtonElement>('[data-wb-carousel-pause]')!
      expect(pause.getAttribute('aria-label')).toBe('Otomatik geçişi durdur')
      vi.advanceTimersByTime(3000)
      expect(at()).toBe(1)
      root.dispatchEvent(new MouseEvent('mouseenter'))
      vi.advanceTimersByTime(9000)
      expect(at()).toBe(1)
      root.dispatchEvent(new MouseEvent('mouseleave'))
      vi.advanceTimersByTime(3000)
      expect(at()).toBe(2)
      pause.click()
      expect(pause.getAttribute('aria-label')).toBe('Otomatik geçişi başlat')
      vi.advanceTimersByTime(9000)
      expect(at()).toBe(2)
    } finally {
      vi.useRealTimers()
    }
  })
})
