import { Fragment, createElement, useMemo, type CSSProperties, type ReactNode } from 'react'
import { CircleUserRound, Heart, Image as ImageIcon, Minus, Plus, ShoppingCart, Star } from 'lucide-react'
import type { DynSettings, DynWidget, ShopCardPart } from '../types'
import { cn } from '../ui'
import { liveHref } from '../live/ctx'
import { LiveMenu } from '../live/ui'
import { t } from '../i18n'
import type { DynMode } from './ctx'
import { SHOP_FILTER_IDS, SHOP_FILTER_LABELS } from './shop-options'
import { cleanHtml } from './format'
import type { DynLanguage, DynProduct, DynShop } from './types'

/*
 * Pursae Commerce widgets and the language switcher (contract §11.12). One element tree per
 * widget, like widgets.tsx: the editor draws it from the shop sample (DynContext.shop); the
 * published snapshot carries placeholders only: data-wb-slot plus data-wb-item (the cell id), and
 * the server fills every slot with the store's own markup, reading the cell's settings from the
 * stored doc. Store forms, prices and buttons therefore never sit in the snapshot.
 */

type P = Record<string, unknown>

const MUTED: CSSProperties = { color: 'var(--muted)' }
const PRIMARY: CSSProperties = { background: 'var(--btn-bg)', color: 'var(--btn-fg)', borderRadius: 'var(--r-btn)' }
const SOFT: CSSProperties = { background: 'color-mix(in srgb, var(--fg) 5%, transparent)', borderRadius: 'var(--r-card)' }
const DASHED: CSSProperties = { border: '1.5px dashed var(--line)', borderRadius: 'var(--r-card)' }

/** Store markup inside a widget (the server fills it with Commerce's own classes). */
const SHOP = 'wb-shop'
/** The language switcher's list or select (pll_the_languages markup). */
const LANGS =
  '[&_ul]:m-0 [&_ul]:flex [&_ul]:list-none [&_ul]:flex-wrap [&_ul]:items-center [&_ul]:gap-x-4 [&_ul]:gap-y-1 [&_ul]:p-0 [&_li]:list-none [&_a]:inline-flex [&_a]:items-center [&_a]:gap-1.5 [&_a]:transition-opacity [&_a:hover]:opacity-70 [&_.current-lang_a]:font-semibold [&_select]:h-10 [&_select]:rounded-[min(var(--r-btn),10px)] [&_select]:border [&_select]:border-(--line) [&_select]:bg-transparent [&_select]:px-3'

const tagOf = (d: DynSettings, fallback: string) => (d.tag && /^(h[1-6]|p|div|span)$/.test(d.tag) ? d.tag : fallback)
const clamp = (v: number | undefined, lo: number, hi: number, d: number) => (v && v >= lo && v <= hi ? Math.round(v) : d)
const ids = (csv: string | undefined) => (csv && /^[1-9][0-9]{0,18}(,[1-9][0-9]{0,18}){0,23}$/.test(csv) ? csv.split(',').map(Number) : [])

/** The product a product widget shows in the editor: the cell's own product, else the preview product. */
function productOf(shop: DynShop | null | undefined, d: DynSettings): DynProduct | null {
  if (!shop) return null
  if (d.product && d.product > 0) return shop.products.find((p) => p.id === d.product) ?? (shop.product?.id === d.product ? shop.product : null)
  return shop.product ?? shop.products[0] ?? null
}

/** Products a shop-products cell shows in the editor (the server runs the real query). */
function productsOf(shop: DynShop | null | undefined, d: DynSettings): DynProduct[] {
  if (!shop) return []
  let list = [...shop.products]
  const source = d.source ?? 'recent'
  if (source === 'sale') list = list.filter((p) => p.onSale)
  if (source === 'ids') {
    const want = ids(d.ids)
    list = want.map((id) => list.find((p) => p.id === id)).filter((p): p is DynProduct => !!p)
  }
  if (source === 'top-rated') list.sort((a, b) => b.rating - a.rating)
  const cats = ids(d.cats)
  if (cats.length) list = list.filter((p) => p.categories.some((c) => cats.includes(c)))
  if (source !== 'ids' && source !== 'top-rated') {
    if (d.orderBy === 'title') list.sort((a, b) => a.title.localeCompare(b.title))
    if (d.order === 'asc' && (d.orderBy ?? 'date') === 'date') list.reverse()
    if (d.order === 'desc' && d.orderBy === 'title') list.reverse()
  }
  return list.slice(0, clamp(d.limit, 1, 24, 8))
}

const Price = ({ html, className }: { html: string; className?: string }) => {
  const safe = useMemo(() => cleanHtml(html), [html])
  return <span className={cn('wb-price [&_del]:mr-1.5 [&_del]:opacity-60 [&_ins]:no-underline [&_.screen-reader-text]:sr-only', className)} dangerouslySetInnerHTML={{ __html: safe }} />
}

function Pic({ p, className, style }: { p: DynProduct | null; className?: string; style?: CSSProperties }) {
  if (p?.image) return <img src={p.image.url} alt={p.image.alt} width={p.image.width} height={p.image.height} loading="lazy" className={cn('block w-full object-cover', className)} style={style} />
  return (
    <div className={cn('grid w-full place-items-center', className)} style={{ background: 'color-mix(in srgb, var(--fg) 6%, transparent)', color: 'var(--muted)', ...style }}>
      <ImageIcon size={26} strokeWidth={1.4} aria-hidden />
    </div>
  )
}

function Button({ children }: { children: ReactNode }) {
  return (
    <span className="inline-flex h-10 items-center justify-center px-4 text-[14px] font-semibold" style={PRIMARY}>
      {children}
    </span>
  )
}

/** A product with the widget's own card parts (patch 0055), in their order. */
function PartsCard({ p, parts, shop }: { p: DynProduct; parts: ShopCardPart[]; shop: DynShop }) {
  const badge = parts.includes('badge') && p.onSale
  const cat = shop.categories.find((c) => p.categories.includes(c.id))
  const one: Record<ShopCardPart, ReactNode> = {
    image: (
      <div className="relative w-full">
        <Pic p={p} className="aspect-square" style={{ borderRadius: 'var(--r-card)' }} />
        {badge && <SaleBadge className="absolute left-2 top-2" />}
      </div>
    ),
    badge: badge && !parts.includes('image') ? <SaleBadge /> : null,
    category: cat ? <span className="text-[13px]" style={MUTED}>{cat.name}</span> : null,
    title: <p className="w-full truncate text-[15px] font-semibold">{p.title}</p>,
    rating: p.ratingCount > 0 ? <Stars value={p.rating} /> : null,
    price: <Price html={p.priceHtml} className="text-[14.5px]" />,
    stock: <span className="text-[13px]" style={MUTED}>{p.inStock ? t('In stock') : t('Out of stock')}</span>,
    excerpt: <span aria-hidden className="h-2 w-4/5 rounded-full" style={{ background: 'color-mix(in srgb, var(--fg) 8%, transparent)' }} />,
    button: <Button>{p.addToCartText || t('Add to cart')}</Button>,
    extras: <Heart size={16} aria-hidden style={MUTED} />,
  }
  return (
    <div className="flex min-w-0 flex-col items-start gap-2">
      {parts.map((k) => one[k] && <Fragment key={k}>{one[k]}</Fragment>)}
    </div>
  )
}

function Card({ p }: { p: DynProduct }) {
  return (
    <div className="flex min-w-0 flex-col gap-2.5">
      <div className="relative">
        <Pic p={p} className="aspect-square" style={{ borderRadius: 'var(--r-card)' }} />
        {p.onSale && <SaleBadge className="absolute left-2 top-2" />}
      </div>
      <p className="truncate text-[15px] font-semibold">{p.title}</p>
      <Price html={p.priceHtml} className="text-[14.5px]" />
      <span>
        <Button>{p.addToCartText || t('Add to cart')}</Button>
      </span>
    </div>
  )
}

function Grid({ items, cols, d, shop }: { items: DynProduct[]; cols: number; d?: DynSettings; shop?: DynShop | null }) {
  const parts = d?.card?.length && shop ? d.card : null
  const card = (p: DynProduct) => (parts ? <PartsCard key={p.id} p={p} parts={parts} shop={shop!} /> : <Card key={p.id} p={p} />)
  if (d?.view === 'list')
    return (
      <div className="grid gap-6">
        {items.map((p) => (
          <div key={p.id} className="max-w-[420px]">
            {card(p)}
          </div>
        ))}
      </div>
    )
  if (d?.view === 'carousel')
    return (
      <div className="flex gap-6 overflow-x-auto">
        {items.map((p) => (
          <div key={p.id} className="w-[23%] min-w-[200px] shrink-0">
            {card(p)}
          </div>
        ))}
      </div>
    )
  return (
    <div className="grid gap-6" style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}>
      {items.map(card)}
    </div>
  )
}

function SaleBadge({ className }: { className?: string }) {
  return (
    <span className={cn('inline-flex items-center px-2.5 py-1 text-[12px] font-bold uppercase tracking-wide', className)} style={{ ...PRIMARY, borderRadius: 999 }}>
      {t('Sale!')}
    </span>
  )
}

function Stars({ value }: { value: number }) {
  return (
    <span className="inline-flex items-center gap-0.5" aria-hidden>
      {[1, 2, 3, 4, 5].map((i) => (
        <Star key={i} size={15} strokeWidth={1.6} fill={i <= Math.round(value) ? 'currentColor' : 'none'} />
      ))}
    </span>
  )
}

/** A language-neutral stand-in for store markup the editor cannot draw (cart, checkout, notices). */
function StandIn({ title, hint, lines = 3 }: { title: string; hint: string; lines?: number }) {
  return (
    <div className="p-6" style={DASHED}>
      <p className="flex items-center gap-2 text-[16px] font-semibold">
        <ShoppingCart size={17} aria-hidden />
        {title}
      </p>
      {Array.from({ length: lines }, (_, i) => (
        <div key={i} aria-hidden className="mt-3 h-2.5 rounded-full" style={{ width: `${[78, 62, 70, 55][i % 4]}%`, background: 'color-mix(in srgb, var(--fg) 8%, transparent)' }} />
      ))}
      <p className="mt-3 text-[12.5px]" style={MUTED}>
        {hint}
      </p>
    </div>
  )
}

function NoProduct({ editing }: { editing: boolean }) {
  if (!editing) return null
  return (
    <p className="px-3 py-2 text-[13px]" style={{ ...MUTED, ...DASHED }}>
      {t('No product to preview. Pick one in the widget settings, or preview the template with a product.')}
    </p>
  )
}

const viewClass = (d: DynSettings) => (d.view === 'list' || d.view === 'carousel' ? `wb-view-${d.view}` : '')

/** A shop or product widget. `itemId` is the cell id the server reads the settings by. */
export function ShopWidget({ w, d, m, editing, itemId }: { w: DynWidget; d: DynSettings; m: DynMode; editing: boolean; itemId: string }) {
  const shop = m.ctx.shop ?? null
  /** Placeholder attributes of a slot element (published snapshot only). */
  const ph = (slot: string, extra: P = {}): P => (m.ph ? { 'data-wb-slot': slot, 'data-wb-item': itemId, ...extra } : {})
  if (!m.ph && !shop) {
    return editing ? (
      <p className="px-3 py-2 text-[13px]" style={{ ...MUTED, ...DASHED }}>
        {t('Turn on Pursae Commerce to use the shop widgets.')}
      </p>
    ) : null
  }
  const product = productOf(shop, d)
  switch (w) {
    case 'shop-products': {
      if (m.ph) return <div className={cn(SHOP, 'wb-products', viewClass(d))} {...ph('shop.products')} />
      const items = productsOf(shop, d)
      return items.length ? <Grid items={items} cols={clamp(d.columns, 1, 6, 4)} d={d} shop={shop} /> : <p style={MUTED}>{t('No products were found matching your selection.')}</p>
    }
    case 'shop-categories': {
      if (m.ph) return <div className={cn(SHOP, 'wb-categories')} {...ph('shop.categories')} />
      const only = ids(d.cats)
      const cats = (shop?.categories ?? []).filter(
        (c) => (!only.length || only.includes(c.id)) && (d.parent === undefined || d.parent === '' || String(c.parent) === d.parent) && (d.hideEmpty === false || c.count > 0),
      )
      const n = clamp(d.limit, 1, 24, cats.length || 1)
      return (
        <div className="grid gap-5" style={{ gridTemplateColumns: `repeat(${clamp(d.columns, 1, 6, 4)}, minmax(0, 1fr))` }}>
          {cats.slice(0, n).map((c) => (
            <div key={c.id} className="flex flex-col gap-2">
              <div className="grid aspect-square place-items-center" style={SOFT}>
                {c.image ? <img src={c.image.url} alt={c.image.alt} className="size-full object-cover" style={{ borderRadius: 'var(--r-card)' }} /> : <ImageIcon size={24} strokeWidth={1.4} aria-hidden style={MUTED} />}
              </div>
              <p className="text-[15px] font-semibold">
                {c.name} <span style={MUTED}>({c.count})</span>
              </p>
            </div>
          ))}
        </div>
      )
    }
    case 'shop-add-to-cart':
      if (m.ph)
        return (
          <div className={cn(SHOP, 'wb-add-to-cart flex flex-wrap items-center gap-3')}>
            {d.showPrice && <span className="price wb-product-price" {...ph('product.price')} />}
            <span {...ph('product.add-to-cart-button')} />
          </div>
        )
      if (!product) return <NoProduct editing={editing} />
      return (
        <div className="flex flex-wrap items-center gap-3">
          {d.showPrice && <Price html={product.priceHtml} className="text-[16px] font-semibold" />}
          <Button>{product.addToCartText || t('Add to cart')}</Button>
        </div>
      )
    case 'shop-account': {
      const body = m.ph ? <div className={cn(SHOP, 'wb-account')} {...ph('shop.account')} /> : <p className="text-[14px]" style={MUTED}>{t('Log in, or the account menu of a signed-in customer.')}</p>
      if (d.dropdown === false || !m.live) return d.dropdown === false ? body : <CircleUserRound size={22} aria-hidden />
      return (
        <LiveMenu
          label={t('Account')}
          className="wb-account-menu relative inline-block"
          summaryClass="inline-flex items-center"
          panelClass="absolute right-0 top-full z-50 mt-2 w-[260px] max-w-[90vw] p-5 shadow-[0_30px_40px_-30px_rgba(0,0,0,.35)]"
          panelStyle={{ background: 'var(--bg)', color: 'var(--fg)', borderRadius: 'min(var(--r-card), 14px)' }}
          icon={<CircleUserRound size={22} aria-hidden />}
        >
          {body}
        </LiveMenu>
      )
    }
    case 'shop-account-page':
      if (m.ph) return <div className={cn(SHOP, 'wb-account-page')} {...ph('shop.account-page')} />
      return <StandIn title={t('My account')} hint={t('The sign-in form or the customer’s account shows here on the My account page.')} lines={4} />
    case 'shop-wishlist':
      if (m.ph) return <div className={cn(SHOP, 'wb-wishlist')} {...ph('shop.wishlist')} />
      if (d.list) return <StandIn title={t('Wishlist')} hint={t('The visitor’s saved products show here.')} />
      return (
        <span className="inline-flex items-center gap-2 text-[14px]">
          <Heart size={20} aria-hidden /> {t('Wishlist')}
        </span>
      )
    case 'shop-filters':
      if (m.ph) return <div className={cn(SHOP, 'wb-filters')} {...ph('shop.filters')} />
      return (
        <div className="grid gap-5">
          {(d.filters?.length ? d.filters : SHOP_FILTER_IDS).map((f) => (
            <div key={f}>
              <p className="text-[14.5px] font-semibold">{SHOP_FILTER_LABELS[f]}</p>
              <span aria-hidden className="mt-2.5 block h-2 w-3/4 rounded-full" style={{ background: 'color-mix(in srgb, var(--fg) 8%, transparent)' }} />
              <span aria-hidden className="mt-2 block h-2 w-1/2 rounded-full" style={{ background: 'color-mix(in srgb, var(--fg) 8%, transparent)' }} />
            </div>
          ))}
        </div>
      )
    case 'shop-cart':
      return <CartIcon m={m} d={d} shop={shop} ph={ph} />
    case 'shop-mini-cart':
      if (m.ph) return <div className={cn(SHOP, 'widget_shopping_cart wb-mini-cart')} {...ph('shop.mini-cart')} />
      return <p className="text-[14px]" style={MUTED}>{t('No products in the cart.')}</p>
    case 'shop-notices':
      if (m.ph) return <div className={cn(SHOP, 'wb-notices')} {...ph('shop.notices')} />
      return editing ? <p className="px-3 py-2 text-[13px]" style={{ ...MUTED, ...DASHED }}>{t('Store messages (added to cart, errors) show here.')}</p> : null
    case 'shop-cart-page':
      if (m.ph) return <div className={cn(SHOP, 'wb-cart-page')} {...ph('shop.cart-page')} />
      return <StandIn title={t('Cart')} hint={t('The cart shows here when this is the Cart page.')} lines={4} />
    case 'shop-checkout-page':
      if (m.ph) return <div className={cn(SHOP, 'wb-checkout-page')} {...ph('shop.checkout-page')} />
      return <StandIn title={t('Checkout')} hint={t('The checkout form shows here when this is the Checkout page.')} lines={4} />
    case 'product-title': {
      const tag = tagOf(d, 'h1')
      const cls = 'product_title entry-title'
      if (m.ph) {
        if (!d.link) return createElement(tag, { className: cls, ...ph('product.title') })
        return createElement(tag, { className: cls }, <a key="a" {...ph('product.url')}><span {...ph('product.title')} /></a>)
      }
      if (!product) return <NoProduct editing={editing} />
      return createElement(tag, { className: cls }, d.link ? <a key="a" href={liveHref(product.url)}>{product.title}</a> : product.title)
    }
    case 'product-images': {
      const gallery = d.gallery !== false
      if (m.ph) {
        if (gallery) return <div className={cn(SHOP, 'wb-product-gallery')} {...ph('product.gallery')} />
        const size = d.size && ['thumbnail', 'medium', 'large', 'full'].includes(d.size) ? d.size : 'large'
        return <img alt="" loading="lazy" className="block h-auto w-full" style={{ borderRadius: 'var(--r-card)' }} {...ph('product.image', { 'data-wb-size': size })} />
      }
      if (!product) return <NoProduct editing={editing} />
      return (
        <div className="flex flex-col gap-3">
          <Pic p={product} className="aspect-square" style={{ borderRadius: 'var(--r-card)' }} />
          {gallery && product.gallery.length > 0 && (
            <div className="grid grid-cols-4 gap-3">
              {product.gallery.slice(0, 4).map((g, i) => (
                <img key={i} src={g.url} alt={g.alt} className="aspect-square w-full object-cover" style={{ borderRadius: 'min(var(--r-card), 10px)' }} />
              ))}
            </div>
          )}
        </div>
      )
    }
    case 'product-price':
      if (m.ph) return <p className="price wb-product-price" {...ph('product.price')} />
      if (!product) return <NoProduct editing={editing} />
      return (
        <p className="price wb-product-price">
          <Price html={product.priceHtml} />
        </p>
      )
    case 'product-add-to-cart':
      if (m.ph) return <div className={cn(SHOP, 'wb-product-add-to-cart')} {...ph('product.add-to-cart')} />
      if (!product) return <NoProduct editing={editing} />
      return (
        <div className="flex flex-wrap items-center gap-3">
          <span className="inline-flex h-10 items-center gap-3 px-3" style={{ border: '1px solid var(--line)', borderRadius: 'min(var(--r-btn), 10px)' }}>
            <Minus size={14} aria-hidden />1<Plus size={14} aria-hidden />
          </span>
          <Button>{product.addToCartText || t('Add to cart')}</Button>
        </div>
      )
    case 'product-rating':
      if (m.ph) return <div className={cn(SHOP, 'wb-product-rating')} {...ph('product.rating', { 'data-wb-if': 'product.rating' })} />
      if (!product || (!product.ratingCount && !editing)) return null
      return (
        <p className="flex items-center gap-2 text-[14px]">
          <Stars value={product.rating || 0} />
          <span style={MUTED}>({product.ratingCount})</span>
        </p>
      )
    case 'product-stock':
      if (m.ph) return <div className={cn(SHOP, 'wb-product-stock')} {...ph('product.stock')} />
      if (!product) return <NoProduct editing={editing} />
      return product.stockHtml ? <div className="text-[14px]" dangerouslySetInnerHTML={{ __html: cleanHtml(product.stockHtml) }} /> : <p className="text-[14px]" style={MUTED}>{product.inStock ? t('In stock') : t('Out of stock')}</p>
    case 'product-meta':
      if (m.ph) return <div className={cn(SHOP, 'wb-product-meta')} {...ph('product.meta')} />
      if (!product) return <NoProduct editing={editing} />
      return (
        <p className="text-[13.5px]" style={MUTED}>
          {product.sku ? `${t('SKU:')} ${product.sku}` : t('SKU, categories and tags')}
        </p>
      )
    case 'product-short-desc':
    case 'product-content': {
      const slot = w === 'product-content' ? 'product.description' : 'product.short-description'
      if (m.ph) return <div className={cn(SHOP, 'wb-product-text')} {...ph(slot)} />
      if (!product) return <NoProduct editing={editing} />
      const raw = w === 'product-content' ? product.contentHtml : product.shortHtml
      return raw ? <ProductText raw={raw} /> : editing ? <p style={MUTED}>{t('This product has no text here yet.')}</p> : null
    }
    case 'product-tabs':
      if (m.ph) return <div className={cn(SHOP, 'wb-product-tabs')} {...ph('product.tabs')} />
      return (
        <div>
          <div className="flex gap-5 border-b text-[14.5px] font-semibold" style={{ borderColor: 'var(--line)' }}>
            {[t('Description'), t('Additional information'), t('Reviews')].map((x, i) => (
              <span key={x} className="-mb-px pb-2" style={i === 0 ? { borderBottom: '2px solid var(--fg)' } : MUTED}>
                {x}
              </span>
            ))}
          </div>
          {product?.contentHtml ? <ProductText raw={product.contentHtml} className="mt-4" /> : <StandIn title={t('Description')} hint={t('The product tabs show here.')} lines={2} />}
        </div>
      )
    case 'product-related':
    case 'product-upsells': {
      const slot = w === 'product-related' ? 'product.related' : 'product.upsells'
      if (m.ph) return <div className={cn(SHOP, 'wb-product-list')} {...ph(slot)} />
      const items = (shop?.products ?? []).filter((p) => p.id !== product?.id).slice(0, 4)
      return (
        <div className="flex flex-col gap-4">
          <p className="text-[20px] font-semibold">{w === 'product-related' ? t('Related products') : t('You may also like…')}</p>
          <Grid items={items} cols={4} />
        </div>
      )
    }
    case 'product-sale-badge':
      if (m.ph) return <span className="onsale wb-onsale" {...ph('product.on-sale', { 'data-wb-if': 'product.on-sale' })} />
      if (!product || (!product.onSale && !editing)) return null
      return <SaleBadge />
    case 'shop-archive-products':
      if (m.ph) return <div className={cn(SHOP, 'wb-archive-products', viewClass(d))} {...ph('shop.archive')} />
      return <Grid items={(shop?.products ?? []).slice(0, 8)} cols={4} d={d} shop={shop} />
    case 'shop-archive-title': {
      const tag = tagOf(d, 'h1')
      if (m.ph) return createElement(tag, { className: 'woocommerce-products-header__title page-title', ...ph('shop.archive-title') })
      return createElement(tag, { className: 'woocommerce-products-header__title page-title' }, m.ctx.post?.title || t('Shop'))
    }
    case 'shop-archive-desc':
      if (m.ph) return <div className={cn(SHOP, 'wb-archive-desc')} {...ph('shop.archive-desc')} />
      return m.ctx.post?.excerpt ? <p>{m.ctx.post.excerpt}</p> : editing ? <p style={MUTED}>{t('The category description shows here.')}</p> : null
    case 'shop-breadcrumb':
      if (m.ph) return <nav className={cn(SHOP, 'wb-breadcrumb')} aria-label="Breadcrumb" {...ph('shop.breadcrumb')} />
      return (
        <nav aria-label="Breadcrumb" className="text-[13.5px]" style={MUTED}>
          {t('Home')} / {m.ctx.post?.title || t('Shop')}
        </nav>
      )
  }
  return null
}

function ProductText({ raw, className }: { raw: string; className?: string }) {
  const safe = useMemo(() => cleanHtml(raw), [raw])
  return <div className={cn('text-[16px] leading-[1.7] [&>*:first-child]:mt-0 [&>*:last-child]:mb-0 [&_p]:my-3 [&_ul]:list-disc [&_ul]:pl-6', className)} dangerouslySetInnerHTML={{ __html: safe }} />
}

function CartIcon({ m, d, shop, ph }: { m: DynMode; d: DynSettings; shop: DynShop | null; ph: (slot: string, extra?: P) => P }) {
  const count = (
    <span className="wb-cart-count inline-grid min-w-5 place-items-center rounded-full px-1.5 text-[11.5px] font-bold leading-5" style={{ background: 'var(--btn-bg)', color: 'var(--btn-fg)' }} {...(m.ph ? ph('shop.cart-count') : { children: shop?.cart.count ?? 0 })} />
  )
  const total = d.showTotal ? <span className="text-[14px] font-semibold" {...(m.ph ? ph('shop.cart-subtotal') : { dangerouslySetInnerHTML: { __html: cleanHtml(shop?.cart.subtotalHtml ?? '') } })} /> : null
  const icon = (
    <>
      <ShoppingCart size={22} aria-hidden />
      {count}
      {total}
    </>
  )
  if (d.dropdown !== false && m.live)
    return (
      <LiveMenu
        label={t('Cart')}
        className="wb-cart-menu relative inline-block"
        summaryClass="inline-flex items-center gap-2"
        panelClass="absolute right-0 top-full z-50 mt-2 w-[320px] max-w-[90vw] p-5 shadow-[0_30px_40px_-30px_rgba(0,0,0,.35)]"
        panelStyle={{ background: 'var(--bg)', color: 'var(--fg)', borderRadius: 'min(var(--r-card), 14px)' }}
        icon={icon}
      >
        {m.ph ? <div className="wb-shop widget_shopping_cart wb-mini-cart" {...ph('shop.mini-cart')} /> : <p className="text-[14px]" style={MUTED}>{t('No products in the cart.')}</p>}
      </LiveMenu>
    )
  return (
    <a className="wb-cart inline-flex items-center gap-2" aria-label={t('Cart')} {...(m.ph ? ph('shop.cart-url') : { href: liveHref(shop?.cartUrl) })}>
      {icon}
    </a>
  )
}

/** The Pursae Multi Language switcher: the languages as links (or a select), filled by the server. */
export function LanguageSwitcher({ d, m, editing, itemId }: { d: DynSettings; m: DynMode; editing: boolean; itemId: string }) {
  if (m.ph) return <div className={cn('wb-langs', LANGS)} data-wb-slot="site.languages" data-wb-item={itemId} />
  const langs: DynLanguage[] = (m.ctx.languages ?? []).filter((l) => !(d.hideCurrent && l.current))
  if (!langs.length)
    return editing ? (
      <p className="px-3 py-2 text-[13px]" style={{ ...MUTED, ...DASHED }}>
        {t('Turn on Pursae Multi Language and add languages to show the switcher.')}
      </p>
    ) : null
  const label = (l: DynLanguage) => [d.flags && l.flag ? l.flag : '', d.names !== false || !d.flags || !l.flag ? l.name : ''].filter(Boolean).join(' ')
  if (d.dropdown)
    return (
      <div className={cn('wb-langs', LANGS)}>
        <select value={langs.find((l) => l.current)?.slug} disabled={editing} onChange={() => {}} aria-label={t('Language')}>
          {langs.map((l) => (
            <option key={l.slug} value={l.slug}>
              {label(l)}
            </option>
          ))}
        </select>
      </div>
    )
  return (
    <div className={cn('wb-langs', LANGS)}>
      <ul>
        {langs.map((l) => (
          <li key={l.slug} className={l.current ? 'current-lang' : undefined}>
            <a href={liveHref(l.url)} aria-current={l.current ? 'true' : undefined}>
              {label(l)}
            </a>
          </li>
        ))}
      </ul>
    </div>
  )
}
