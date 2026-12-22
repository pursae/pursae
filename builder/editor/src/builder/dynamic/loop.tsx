import type { CSSProperties, ReactNode } from 'react'
import { Repeat } from 'lucide-react'
import { getGrid } from '../data'
import { NestedLayout, secPad } from '../sections'
import { useB } from '../store'
import type { Section } from '../types'
import { cn } from '../ui'
import { GRID_CLS, W, gridStyle } from '../variants/kit'
import { t } from '../i18n'
import { LoopPostCtx, useDyn, type DynMode } from './ctx'
import { paginationHtml } from './format'
import { loopQuery } from './model'
import type { DynPost } from './types'
import { PAGINATION } from './widgets'
import { Strip, stripStyle } from './strip'

/*
 * The 'loop' section (contract §11.4): a grid of post cards. The card design is items[0].sub (a
 * layout container whose cells hold post widgets), the query is `content`, the grid `section.grid`.
 * The snapshot holds one card template in a data-wb-loop list (the server repeats it per post and
 * reads the query from the stored doc, never from the markup); the editor draws the sample posts.
 */

const MUTED = { color: 'var(--muted)' }

const CARD = 'flex min-w-0 flex-col'
/** List: from tablet width up, the first widget of a grid card (the picture) stands left of the others. */
const LIST_ITEM = '@3xl:[&>.nf>div>div>.grid]:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]! @3xl:[&>.nf>div>div>.grid]:gap-x-8! @3xl:[&>.nf>div>div>.grid>.cell]:col-start-2 @3xl:[&>.nf>div>div>.grid>.cell:first-child]:col-start-1 @3xl:[&>.nf>div>div>.grid>.cell:first-child]:row-[1/span_var(--rows)]'
const TIME_ITEM = "relative before:absolute before:-left-10 before:top-2 before:size-4 before:rounded-full before:border-4 before:border-(--bg) before:bg-(--brand) before:content-['']"

/** Sample posts of a loop: the view's posts, a custom query shaped like the real one. */
function samplePosts(m: DynMode, s: Section): DynPost[] {
  const q = loopQuery(s.content)
  if (q.source === 'main') return m.ctx.posts
  let list = m.ctx.posts.filter((p) => q.postType === p.type)
  if (q.exclude === 'current' || q.source === 'related') list = list.filter((p) => p.id !== m.ctx.post?.id)
  return list.slice(Number(q.offset), Number(q.offset) + Number(q.perPage))
}

export function LoopSection({ s }: { s: Section }) {
  const b = useB()
  const m = useDyn()
  const q = loopQuery(s.content)
  const g = getGrid(s)
  const card = s.items[0]?.sub
  const pages = q.source === 'main' && q.pagination !== 'none'
  const view = q.view
  const itemCls = view === 'list' ? `${CARD} ${LIST_ITEM}` : view === 'timeline' ? `${CARD} ${TIME_ITEM}` : CARD
  const itemStyle = view === 'list' ? ({ '--rows': String(Math.max(1, (card?.items.length ?? 2) - 1)) } as CSSProperties) : undefined
  /** The list element around the cards, in the chosen layout. */
  const wrap = (attrs: Record<string, unknown>, cards: ReactNode): ReactNode => {
    if (view === 'carousel') return <Strip id={s.id} live={!!m.live} track={{ ...attrs, style: stripStyle({ m: g.colsM, t: g.colsT, d: g.cols }, g.gapX) }}>{cards}</Strip>
    if (view === 'timeline') return <div {...attrs} className="ml-2 flex flex-col border-l-2 border-(--line) pl-8" style={{ rowGap: Math.max(24, g.gapY) }}>{cards}</div>
    if (view === 'list') return <div {...attrs} className="grid grid-cols-1" style={{ rowGap: Math.max(24, g.gapY) }}>{cards}</div>
    return <div {...attrs} className={GRID_CLS} style={gridStyle(g)}>{cards}</div>
  }
  const drawCard = (key: string | number, inert?: boolean): ReactNode =>
    card ? (
      <div key={key} className={cn(itemCls, inert && 'pointer-events-none')} style={itemStyle} aria-hidden={inert || undefined}>
        <NestedLayout parent={s} sub={card} fill={false} />
      </div>
    ) : null

  if (m.ph)
    return (
      <div style={secPad(s)}>
        <W>
          {wrap(
            { 'data-wb-loop': s.id },
            <>
              <div data-wb-loop-item="" className={itemCls} style={itemStyle}>
                {card && <NestedLayout parent={s} sub={card} fill={false} />}
              </div>
              {q.empty && (
                <p data-wb-loop-empty="" className="col-span-full text-[16px]" style={MUTED}>
                  {q.empty}
                </p>
              )}
            </>,
          )}
          {pages && <nav aria-label="Pagination" data-wb-slot="loop.pagination" className={cn(PAGINATION, 'mt-12 justify-center')} />}
        </W>
      </div>
    )

  const posts = samplePosts(m, s)
  const pag = pages ? paginationHtml(m.ctx.pagination, q.pagination === 'prev-next' ? 'prev-next' : 'numbers') : ''
  return (
    <div style={secPad(s)}>
      <W>
        {posts.length > 0 ? (
          wrap(
            {},
            posts.map((p, i) => (
              <LoopPostCtx.Provider key={p.id} value={p}>
                {drawCard(p.id, !m.live && i > 0)}
              </LoopPostCtx.Provider>
            )),
          )
        ) : q.empty ? (
          <p className="text-[16px]" style={MUTED}>
            {q.empty}
          </p>
        ) : (
          !m.live &&
          !b.preview && (
            <div className="flex items-center gap-2 p-6 text-[14px]" style={{ ...MUTED, border: '1.5px dashed var(--line)', borderRadius: 'var(--r-card)' }}>
              <Repeat size={16} aria-hidden />
              {t('No posts match this loop in the preview.')}
            </div>
          )
        )}
        {pag && <nav aria-label="Pagination" className={cn(PAGINATION, 'mt-12 justify-center')} dangerouslySetInnerHTML={{ __html: pag }} />}
      </W>
    </div>
  )
}
