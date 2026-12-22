import { t } from '../i18n'
import type { ShopCardPart, ShopFilter } from '../types'

/** Parts of a product card and boxes of the filter widget (contract §11.16, patch 0055). */
export const SHOP_CARD_LABELS: Record<ShopCardPart, string> = {
  image: t('Image'),
  badge: t('Sale badge'),
  category: t('Category'),
  title: t('Title'),
  rating: t('Rating'),
  price: t('Price'),
  stock: t('Stock'),
  excerpt: t('Short description'),
  button: t('Add to cart button'),
  extras: t('Wishlist, compare and quick view'),
}
export const SHOP_CARD_DEFAULT: ShopCardPart[] = ['image', 'badge', 'title', 'price', 'button']

export const SHOP_FILTER_LABELS: Record<ShopFilter, string> = {
  active: t('Active filters'),
  search: t('Search'),
  categories: t('Categories'),
  price: t('Price'),
  attributes: t('Attributes'),
  rating: t('Rating'),
  stock: t('Availability'),
}
export const SHOP_FILTER_IDS = Object.keys(SHOP_FILTER_LABELS) as ShopFilter[]
