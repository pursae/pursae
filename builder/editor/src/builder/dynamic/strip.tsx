import type { CSSProperties, ReactNode } from 'react'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { cn } from '../ui'

/*
 * A strip of cards that scrolls sideways (patch 0058): logo and content carousels, post carousels.
 * It snaps and scrolls without scripts; the runtime (`carousel`) shows the arrows and plays it.
 */

const CTL = 'inline-flex size-10 shrink-0 cursor-pointer items-center justify-center rounded-full border transition-opacity disabled:cursor-default disabled:opacity-40'
const CTL_STYLE: CSSProperties = { borderColor: 'var(--line)', color: 'var(--fg)', background: 'var(--bg)' }

export const STRIP_CLS = 'grid grid-flow-col auto-cols-(--cm) @3xl:auto-cols-(--ct) @5xl:auto-cols-(--cd) snap-x snap-mandatory overflow-x-auto overscroll-x-contain [scrollbar-width:none] [&::-webkit-scrollbar]:hidden [&>*]:snap-start'

const col = (n: number, gap: number) => `calc((100% - ${(n - 1) * gap}px) / ${n})`
export const stripStyle = (cols: { m: number; t: number; d: number }, gap: number) => ({ '--cm': col(cols.m, gap), '--ct': col(cols.t, gap), '--cd': col(cols.d, gap), columnGap: gap }) as CSSProperties

export function Strip({ id, live, auto = 0, track, children }: { id: string; live: boolean; auto?: number; track: { style: CSSProperties; className?: string } & Record<string, unknown>; children: ReactNode }) {
  const tab = live ? undefined : -1
  return (
    <div data-wb-carousel={live ? id : undefined} data-wb-autoplay={live && auto ? String(auto) : undefined}>
      <div {...track} data-wb-carousel-track="" className={cn(STRIP_CLS, track.className)}>
        {children}
      </div>
      <div data-wb-carousel-ui="" hidden={live} className="mt-6 flex items-center justify-center gap-3">
        <button type="button" data-wb-carousel-prev="" className={CTL} style={CTL_STYLE} tabIndex={tab}>
          <ChevronLeft aria-hidden="true" className="size-5" />
        </button>
        <button type="button" data-wb-carousel-next="" className={CTL} style={CTL_STYLE} tabIndex={tab}>
          <ChevronRight aria-hidden="true" className="size-5" />
        </button>
        {auto > 0 && <button type="button" data-wb-carousel-pause="" className={cn(CTL, 'text-[13px]')} style={CTL_STYLE} tabIndex={tab} />}
      </div>
    </div>
  )
}
