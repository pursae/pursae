/**
 * Built-in sample data for dynamic widgets: used when the host supplies none (the standalone app,
 * the parity harness, fixtures). A CMS host passes the site's real content instead
 * (BuilderHost.dynamic). Document-like content, so plain English and not translated.
 */
import { IMAGES } from '../data'
import type { DynContext, DynImage, DynMenuItem, DynPost, DynProduct, DynShop } from './types'

const HOME = 'https://pursae.dev'

const image = (n: number): DynImage => ({ url: IMAGES[n].url, width: 1400, height: 933, alt: IMAGES[n].alt })

const BODY = [
  '<p>Pursae keeps the parts of WordPress people rely on and rewrites the rest in Go: one binary, one PostgreSQL database and plugins that run in a WebAssembly sandbox.</p>',
  '<h2>Why a rewrite?</h2>',
  '<p>Most sites spend their time waiting on PHP workers and on the database. A compiled server with a connection pool answers the same pages with a fraction of the memory.</p>',
  '<ul><li>The dashboard and the block editor work as before.</li><li>Themes and menus keep their familiar shape.</li><li>Caching is built in.</li></ul>',
  '<blockquote><p>We moved forty sites in an afternoon and our hosting bill halved.</p></blockquote>',
  '<p>Read the migration guide to move an existing site, or start fresh with the built-in theme.</p>',
].join('\n')

const author = { name: 'Ada Lovelace', url: `${HOME}/author/ada/`, avatar: IMAGES[3].url, bio: 'Writes about fast websites, plain HTML and the people who build them.' }

function post(id: number, title: string, slug: string, excerpt: string, day: number, img: number, cat: string, comments: number): DynPost {
  const date = `2026-10-${String(day).padStart(2, '0')}T09:30:00+00:00`
  const text = `October ${day}, 2026`
  return {
    id,
    type: 'post',
    title,
    url: `${HOME}/${slug}/`,
    excerpt,
    contentHtml: BODY,
    date,
    dateText: text,
    modified: date,
    modifiedText: text,
    author,
    image: image(img),
    terms: {
      category: [{ name: cat, url: `${HOME}/category/${cat.toLowerCase()}/` }],
      post_tag: [
        { name: 'Go', url: `${HOME}/tag/go/` },
        { name: 'Performance', url: `${HOME}/tag/performance/` },
      ],
    },
    commentsCount: comments,
    commentsUrl: `${HOME}/${slug}/#comments`,
  }
}

const POSTS: DynPost[] = [
  post(101, 'WordPress, at the speed of Go', 'wordpress-at-the-speed-of-go', 'One binary, one database and a sandbox for plugins: what changes when the core is compiled.', 28, 0, 'News', 4),
  post(102, 'Moving forty sites in an afternoon', 'moving-forty-sites', 'A step-by-step account of a real migration, with the numbers before and after.', 21, 1, 'Guides', 2),
  post(103, 'Designing a header that works on every screen', 'designing-a-header', 'Logo, menu and search: small decisions that make a site easy to find your way around.', 14, 2, 'Design', 0),
  post(104, 'Why plugins run in a sandbox', 'why-plugins-run-in-a-sandbox', 'WebAssembly lets plugins do their job without reaching into the rest of the site.', 7, 4, 'Engineering', 7),
  post(105, 'Caching without the plugin hunt', 'caching-without-plugins', 'The built-in cache knows which pages a change touches, so purges stay small.', 3, 5, 'Engineering', 1),
  post(106, 'A theme in three files', 'a-theme-in-three-files', 'Header, content and footer: the smallest theme that still looks finished.', 1, 6, 'Design', 3),
]

const menu = (labels: [string, string][]): DynMenuItem[] => labels.map(([label, path], i) => ({ id: 900 + i, label, url: `${HOME}${path}`, current: i === 0, children: [] }))

const money = (n: number) => `<span class="woocommerce-Price-amount amount"><bdi><span class="woocommerce-Price-currencySymbol">&#36;</span>${n.toFixed(2)}</bdi></span>`

function product(id: number, title: string, price: number, sale: number | null, img: number, cats: number[]): DynProduct {
  return {
    id,
    type: 'simple',
    title,
    url: `${HOME}/product/${title.toLowerCase().replace(/[^a-z0-9]+/g, '-')}/`,
    sku: `SKU-${id}`,
    priceHtml: sale ? `<del aria-hidden="true">${money(price)}</del> <ins aria-hidden="true">${money(sale)}</ins>` : money(price),
    onSale: !!sale,
    inStock: true,
    stockHtml: '',
    rating: 4,
    ratingCount: 3,
    shortHtml: '<p>Soft organic cotton, cut for every day.</p>',
    contentHtml: '<p>Made from organic cotton and finished by hand. Machine washable.</p>',
    image: image(img),
    gallery: [image((img + 1) % IMAGES.length), image((img + 2) % IMAGES.length)],
    categories: cats,
    addToCartText: 'Add to cart',
  }
}

const PRODUCTS: DynProduct[] = [
  product(201, 'Linen Shirt', 49, 39, 0, [301]),
  product(202, 'Canvas Tote', 25, null, 1, [302]),
  product(203, 'Wool Beanie', 19, null, 2, [301]),
  product(204, 'Ceramic Mug', 14, null, 4, [302]),
]

/** Shop sample of the standalone app and the fixtures. */
export const SAMPLE_SHOP: DynShop = {
  product: PRODUCTS[0],
  products: PRODUCTS,
  categories: [
    { id: 301, name: 'Clothing', url: `${HOME}/product-category/clothing/`, count: 2, parent: 0, image: null },
    { id: 302, name: 'Home', url: `${HOME}/product-category/home/`, count: 2, parent: 0, image: null },
  ],
  cart: { count: 0, subtotalHtml: money(0) },
  shopUrl: `${HOME}/shop/`,
  cartUrl: `${HOME}/cart/`,
  checkoutUrl: `${HOME}/checkout/`,
}

/** The standalone default: a blog with a few posts, two menus and no custom logo. */
export const SAMPLE_DYNAMIC: DynContext = {
  object: 'front',
  site: { title: 'Pursae', tagline: 'WordPress, at the speed of Go', home: HOME, logo: null, year: '2026' },
  locations: [
    { slug: 'primary', name: 'Primary Menu' },
    { slug: 'footer', name: 'Footer Menu' },
  ],
  menus: {
    primary: menu([
      ['Home', '/'],
      ['Blog', '/blog/'],
      ['Guides', '/category/guides/'],
      ['About', '/about/'],
      ['Contact', '/contact/'],
    ]),
    footer: menu([
      ['Privacy', '/privacy/'],
      ['Terms', '/terms/'],
      ['Contact', '/contact/'],
    ]),
  },
  view: { kind: 'single', archiveTitle: 'Category: Engineering', archiveDesc: 'How Pursae works under the hood.', search: 'cache', total: POSTS.length },
  post: POSTS[0],
  posts: POSTS,
  pagination: { current: 1, total: 3 },
  shop: SAMPLE_SHOP,
  languages: [
    { slug: 'en', name: 'English', flag: '🇺🇸', url: `${HOME}/`, current: true },
    { slug: 'de', name: 'Deutsch', flag: '🇩🇪', url: `${HOME}/de/`, current: false },
  ],
}

/** No data at all (a host that has nothing to show yet). */
export const EMPTY_DYNAMIC: DynContext = {
  object: '',
  site: { title: '', tagline: '', home: '', logo: null, year: '' },
  locations: [],
  menus: {},
  view: { kind: 'single', archiveTitle: '', archiveDesc: '', search: '', total: 0 },
  post: null,
  posts: [],
  pagination: { current: 1, total: 1 },
}
