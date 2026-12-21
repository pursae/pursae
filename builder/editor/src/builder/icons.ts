import type { CSSProperties } from 'react'
import {
  Activity,
  ArrowRight,
  AtSign,
  Award,
  BadgeCheck,
  BatteryFull,
  Bell,
  Blocks,
  BookOpen,
  Bot,
  Box,
  Brain,
  Briefcase,
  Building2,
  Calculator,
  Calendar,
  Camera,
  Car,
  ChartColumn,
  ChartPie,
  Check,
  CircleCheck,
  CircleHelp,
  ClipboardList,
  Clock,
  Cloud,
  Code,
  Coffee,
  Cpu,
  CreditCard,
  Database,
  DollarSign,
  Download,
  Droplet,
  Dumbbell,
  Eye,
  FileText,
  Fingerprint,
  Flag,
  Flame,
  Folder,
  Gauge,
  Gift,
  GitBranch,
  Globe,
  GraduationCap,
  Hammer,
  HandHeart,
  Handshake,
  HardDrive,
  Hash,
  Headphones,
  Heart,
  House,
  Image,
  Infinity as InfinityIcon,
  Info,
  Key,
  Layers,
  LayoutGrid,
  LayoutTemplate,
  Leaf,
  Lightbulb,
  Link,
  ListChecks,
  Lock,
  Mail,
  MapPin,
  MessageCircle,
  Mic,
  Monitor,
  Moon,
  MousePointerClick,
  Music,
  Package,
  Paintbrush,
  Palette,
  PawPrint,
  PenTool,
  Percent,
  Phone,
  Pill,
  Plane,
  Plug,
  Puzzle,
  QrCode,
  Quote,
  Receipt,
  RefreshCw,
  Repeat,
  Rocket,
  Scale,
  Search,
  Send,
  Server,
  Settings,
  Share2,
  ShieldCheck,
  ShoppingBag,
  ShoppingCart,
  Smartphone,
  Smile,
  Sparkles,
  Star,
  Stethoscope,
  Store,
  Sun,
  Tag,
  Target,
  Terminal,
  ThumbsUp,
  Timer,
  TrendingUp,
  TriangleAlert,
  Trophy,
  Truck,
  Upload,
  User,
  Users,
  Utensils,
  Video,
  Wallet,
  Wifi,
  Workflow,
  Wrench,
  Zap,
  type LucideIcon,
} from 'lucide-react'
import { FEATURE_ICONS, getGrid } from './data'
import type { ElStyle, Section } from './types'
import { t } from './i18n'

/** Icon library for card / list / quote icons: key → lucide icon + Turkish search words. */
export const ICON_SET: Record<string, { I: LucideIcon; tags: string }> = {
  box: { I: Box, tags: t('box package cube binary') },
  database: { I: Database, tags: t('database data sql') },
  puzzle: { I: Puzzle, tags: t('plugin puzzle module') },
  layout: { I: LayoutTemplate, tags: t('layout template page') },
  timer: { I: Timer, tags: t('timer duration stopwatch') },
  gauge: { I: Gauge, tags: t('speed performance gauge') },
  zap: { I: Zap, tags: t('lightning fast energy') },
  shield: { I: ShieldCheck, tags: t('security protection shield') },
  check: { I: Check, tags: t('check tick correct') },
  'circle-check': { I: CircleCheck, tags: t('check done success') },
  'badge-check': { I: BadgeCheck, tags: t('verified badge approved') },
  quote: { I: Quote, tags: t('quote review quotation') },
  star: { I: Star, tags: t('star favorite rating') },
  heart: { I: Heart, tags: t('heart love like') },
  rocket: { I: Rocket, tags: t('rocket launch start') },
  sparkles: { I: Sparkles, tags: t('sparkles artificial intelligence ai magic') },
  bot: { I: Bot, tags: t('robot bot ai assistant') },
  brain: { I: Brain, tags: t('brain intelligence mind') },
  lock: { I: Lock, tags: t('lock security password') },
  key: { I: Key, tags: t('key access') },
  fingerprint: { I: Fingerprint, tags: t('fingerprint identity') },
  eye: { I: Eye, tags: t('eye visibility watch') },
  user: { I: User, tags: t('user person profile') },
  users: { I: Users, tags: t('team users community') },
  handshake: { I: Handshake, tags: t('handshake partnership deal') },
  'hand-heart': { I: HandHeart, tags: t('help donation support') },
  settings: { I: Settings, tags: t('settings gear configuration') },
  wrench: { I: Wrench, tags: t('wrench repair maintenance tool') },
  hammer: { I: Hammer, tags: t('hammer build construction') },
  code: { I: Code, tags: t('code software developer') },
  terminal: { I: Terminal, tags: t('terminal command console') },
  'git-branch': { I: GitBranch, tags: t('git branch version') },
  cpu: { I: Cpu, tags: t('processor chip hardware') },
  server: { I: Server, tags: t('server hosting') },
  'hard-drive': { I: HardDrive, tags: t('disk storage') },
  cloud: { I: Cloud, tags: t('cloud hosting') },
  globe: { I: Globe, tags: t('globe web internet global') },
  wifi: { I: Wifi, tags: t('wireless connection internet') },
  plug: { I: Plug, tags: t('plug integration connection') },
  workflow: { I: Workflow, tags: t('workflow automation process') },
  blocks: { I: Blocks, tags: t('block module component') },
  layers: { I: Layers, tags: t('layers stack') },
  grid: { I: LayoutGrid, tags: t('grid cards apps') },
  smartphone: { I: Smartphone, tags: t('phone mobile app') },
  monitor: { I: Monitor, tags: t('screen desktop computer') },
  mail: { I: Mail, tags: t('email mail message') },
  phone: { I: Phone, tags: t('phone call contact') },
  message: { I: MessageCircle, tags: t('message chat comment') },
  send: { I: Send, tags: t('send forward') },
  'at-sign': { I: AtSign, tags: t('at sign email') },
  bell: { I: Bell, tags: t('notification bell alert') },
  calendar: { I: Calendar, tags: t('calendar date appointment') },
  clock: { I: Clock, tags: t('clock time') },
  chart: { I: ChartColumn, tags: t('chart statistics analytics') },
  'chart-pie': { I: ChartPie, tags: t('pie chart report') },
  trending: { I: TrendingUp, tags: t('growth increase trend') },
  activity: { I: Activity, tags: t('activity pulse health monitoring') },
  target: { I: Target, tags: t('target focus') },
  search: { I: Search, tags: t('search find magnifier') },
  file: { I: FileText, tags: t('file document') },
  folder: { I: Folder, tags: t('folder files') },
  clipboard: { I: ClipboardList, tags: t('clipboard list task') },
  list: { I: ListChecks, tags: t('list todo checklist') },
  image: { I: Image, tags: t('image picture photo') },
  camera: { I: Camera, tags: t('camera photo') },
  video: { I: Video, tags: t('video film recording') },
  music: { I: Music, tags: t('music sound') },
  mic: { I: Mic, tags: t('microphone podcast audio') },
  headphones: { I: Headphones, tags: t('headphones support listen') },
  palette: { I: Palette, tags: t('palette color design') },
  pen: { I: PenTool, tags: t('pen design drawing') },
  brush: { I: Paintbrush, tags: t('brush paint design') },
  lightbulb: { I: Lightbulb, tags: t('light bulb idea inspiration') },
  book: { I: BookOpen, tags: t('book reading guide documentation') },
  graduation: { I: GraduationCap, tags: t('education graduation school course') },
  briefcase: { I: Briefcase, tags: t('briefcase business career') },
  building: { I: Building2, tags: t('building company office corporate') },
  home: { I: House, tags: t('home house') },
  store: { I: Store, tags: t('store shop') },
  cart: { I: ShoppingCart, tags: t('cart shopping e-commerce') },
  bag: { I: ShoppingBag, tags: t('bag shopping') },
  card: { I: CreditCard, tags: t('credit card payment') },
  wallet: { I: Wallet, tags: t('wallet money payment') },
  dollar: { I: DollarSign, tags: t('money dollar price') },
  percent: { I: Percent, tags: t('percent discount') },
  receipt: { I: Receipt, tags: t('receipt invoice') },
  calculator: { I: Calculator, tags: t('calculator accounting') },
  tag: { I: Tag, tags: t('tag price') },
  gift: { I: Gift, tags: t('gift campaign') },
  package: { I: Package, tags: t('package shipping product') },
  truck: { I: Truck, tags: t('truck shipping delivery') },
  'map-pin': { I: MapPin, tags: t('location map address') },
  plane: { I: Plane, tags: t('plane travel holiday') },
  car: { I: Car, tags: t('car vehicle transport') },
  award: { I: Award, tags: t('award medal quality') },
  trophy: { I: Trophy, tags: t('trophy achievement champion') },
  'thumbs-up': { I: ThumbsUp, tags: t('like thumbs up') },
  smile: { I: Smile, tags: t('smile happy satisfied') },
  flag: { I: Flag, tags: t('flag goal start') },
  leaf: { I: Leaf, tags: t('leaf nature environment organic') },
  sun: { I: Sun, tags: t('sun day energy') },
  moon: { I: Moon, tags: t('moon night dark mode') },
  flame: { I: Flame, tags: t('fire flame popular') },
  droplet: { I: Droplet, tags: t('drop water liquid') },
  paw: { I: PawPrint, tags: t('paw animal pet veterinary') },
  coffee: { I: Coffee, tags: t('coffee cafe break') },
  utensils: { I: Utensils, tags: t('food restaurant kitchen') },
  dumbbell: { I: Dumbbell, tags: t('sports fitness weights') },
  stethoscope: { I: Stethoscope, tags: t('doctor health clinic') },
  pill: { I: Pill, tags: t('medicine pharmacy health') },
  scale: { I: Scale, tags: t('scales law justice') },
  link: { I: Link, tags: t('link') },
  share: { I: Share2, tags: t('share social') },
  download: { I: Download, tags: t('download') },
  upload: { I: Upload, tags: t('upload') },
  refresh: { I: RefreshCw, tags: t('refresh sync update') },
  repeat: { I: Repeat, tags: t('repeat loop') },
  infinity: { I: InfinityIcon, tags: t('infinity unlimited') },
  'qr-code': { I: QrCode, tags: t('qr code') },
  battery: { I: BatteryFull, tags: t('battery charge') },
  hash: { I: Hash, tags: t('hash tag channel') },
  info: { I: Info, tags: t('info') },
  help: { I: CircleHelp, tags: t('help question faq') },
  alert: { I: TriangleAlert, tags: t('warning attention') },
  'arrow-right': { I: ArrowRight, tags: t('arrow right next') },
  click: { I: MousePointerClick, tags: t('click pointer cursor') },
}

export const ICON_KEYS = Object.keys(ICON_SET)

/** Custom icon: an image / SVG URL or data URL instead of a library key. */
export const isIconUrl = (v?: string) => !!v && /^(https?:\/\/|\/|data:image\/)/i.test(v.trim())

/** Element keys that hold an icon: "items.<id>.icon" (card / list icons) or "icon" (section icon, e.g. quote). */
export const isIconEl = (el: string) => el === 'icon' || /^items\.[^.]+\.icon$/.test(el)

/** Sections whose built-in renderer draws editable icons. */
export const ICON_KINDS = ['features', 'hero', 'quote'] as const

/** Resolved look of an icon: section defaults + per-element overrides (`els[el]`). */
export interface IconLook {
  key: string
  url?: string
  show: boolean
  hidden: boolean
  color: string
  size: number
  tile: boolean
  tileSize: number
  tileColor: string
  tileOpacity: number
  radius: number
}

function baseLook(s: Section, el: string): Omit<IconLook, 'key' | 'url' | 'hidden'> & { fallback: string } {
  if (s.kind === 'features') {
    const g = getGrid(s)
    const n = Math.max(0, s.items.findIndex((i) => i.id === el.split('.')[1]))
    const order = Object.keys(FEATURE_ICONS)
    const color = g.iconColor || 'var(--accent)'
    return { fallback: order[n % order.length], show: g.showIcon, color, size: Math.round(g.iconSize * 0.48), tile: true, tileSize: g.iconSize, tileColor: color, tileOpacity: 13, radius: Math.round(g.iconSize / 4) }
  }
  if (s.kind === 'quote') return { fallback: 'quote', show: true, color: 'var(--accent)', size: 34, tile: false, tileSize: 64, tileColor: 'var(--accent)', tileOpacity: 13, radius: 16 }
  return { fallback: 'check', show: true, color: 'currentColor', size: 13, tile: false, tileSize: 24, tileColor: 'var(--accent)', tileOpacity: 13, radius: 6 }
}

export function iconLook(s: Section, el: string): IconLook {
  const { fallback, ...d } = baseLook(s, el)
  const e: ElStyle = s.els?.[el] ?? {}
  const v = el === 'icon' ? s.content.icon : s.items.find((i) => i.id === el.split('.')[1])?.icon
  const url = isIconUrl(v) ? v!.trim() : undefined
  const tileSize = e.tileSize ?? d.tileSize
  const color = e.iconColor || d.color
  return {
    key: v && ICON_SET[v] ? v : fallback,
    url,
    show: d.show,
    hidden: !!e.hide,
    color,
    size: e.iconSize ?? (e.tileSize !== undefined ? Math.round((tileSize * d.size) / d.tileSize) : d.size),
    tile: e.tile ?? d.tile,
    tileSize,
    tileColor: e.bg || (e.iconColor ? color : d.tileColor),
    tileOpacity: e.tileOpacity ?? d.tileOpacity,
    radius: e.radius ?? (e.tileSize !== undefined && s.kind === 'features' ? Math.round(tileSize / 4) : d.radius),
  }
}

/** Tile (background square) style of a resolved icon. */
export function tileCss(l: IconLook): CSSProperties {
  if (!l.tile) return { width: l.size, height: l.size }
  return {
    width: l.tileSize,
    height: l.tileSize,
    borderRadius: l.radius,
    background: l.tileOpacity >= 100 ? l.tileColor : `color-mix(in srgb, ${l.tileColor} ${l.tileOpacity}%, transparent)`,
  }
}

/** Style keys "Tüm kartlara uygula" copies from one icon to its siblings. */
export const ICON_STYLE_KEYS = ['iconColor', 'iconSize', 'tile', 'tileSize', 'bg', 'tileOpacity', 'radius'] as const
