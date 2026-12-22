import type { ReactNode } from 'react'
import { Globe } from 'lucide-react'

const SOCIAL: Record<string, ReactNode> = {
  instagram: (
    <>
      <rect x="3" y="3" width="18" height="18" rx="5" />
      <circle cx="12" cy="12" r="4" />
      <circle cx="17.5" cy="6.5" r=".6" fill="currentColor" />
    </>
  ),
  x: <path d="M4 4l6.6 8.8L4.3 20H6l5.4-6.1L16 20h4l-6.9-9.2L19 4h-1.7l-4.9 5.6L8 4H4z" fill="currentColor" stroke="none" />,
  twitter: <path d="M4 4l6.6 8.8L4.3 20H6l5.4-6.1L16 20h4l-6.9-9.2L19 4h-1.7l-4.9 5.6L8 4H4z" fill="currentColor" stroke="none" />,
  linkedin: (
    <>
      <rect x="3" y="3" width="18" height="18" rx="3" />
      <path d="M8 10.5V17M8 7.2v.1M12 17v-6.5M12 13.5c0-1.7 1-3 2.5-3s2.5 1 2.5 3V17" />
    </>
  ),
  youtube: (
    <>
      <rect x="2.5" y="5.5" width="19" height="13" rx="4" />
      <path d="M10.2 9.4v5.2l4.4-2.6z" fill="currentColor" />
    </>
  ),
  facebook: <path d="M14.5 8.2H17V4.6h-2.7c-2.6 0-4 1.6-4 4.1v2.1H8v3.5h2.3V21h3.6v-6.7h2.6l.5-3.5h-3.1V9.2c0-.6.3-1 1-1z" />,
  github: <path d="M9 19c-4 1.3-4-2-6-2.5m12 5v-3.4c0-1 .1-1.4-.5-2 2.8-.3 5.5-1.4 5.5-6a4.6 4.6 0 0 0-1.3-3.2 4.3 4.3 0 0 0-.1-3.2s-1-.3-3.4 1.3a11.6 11.6 0 0 0-6 0C6.8 2.4 5.8 2.7 5.8 2.7a4.3 4.3 0 0 0-.1 3.2A4.6 4.6 0 0 0 4.4 9.1c0 4.6 2.7 5.7 5.5 6-.6.6-.6 1.2-.5 2V21" />,
  tiktok: <path d="M14 3.5v11.2a3.7 3.7 0 1 1-3.7-3.7M14 3.5c.4 2.6 2.4 4.4 5 4.6" />,
  dribbble: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M8.5 3.7c3.6 4.6 5.7 10 6.6 16.5M3.1 10.6c5.3.3 10.1-.9 14.4-4.4M5.6 18.4c3-4.2 7.7-5.8 15.2-4.7" />
    </>
  ),
  behance: <path d="M3 7h5a2.5 2.5 0 0 1 0 5H3zm0 5h5.5a2.75 2.75 0 0 1 0 5.5H3zM14.5 8h5m-6 6.2h7.3a3.7 3.7 0 1 0-1 2.6" />,
  pinterest: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M11 9.5 8.5 21M10 15c4 1.5 7-1 7-4.5A5 5 0 0 0 7.5 9c0 1 .3 1.8.9 2.3" />
    </>
  ),
}
export const SOCIAL_NAMES: Record<string, string> = { x: 'X', twitter: 'X', instagram: 'Instagram', linkedin: 'LinkedIn', youtube: 'YouTube', facebook: 'Facebook', github: 'GitHub', tiktok: 'TikTok', dribbble: 'Dribbble', behance: 'Behance', pinterest: 'Pinterest' }

export function SocialIcon({ name, size = 18 }: { name: string; size?: number }) {
  const g = SOCIAL[name.toLowerCase()]
  if (!g) return <Globe size={size} strokeWidth={1.7} />
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.7} strokeLinecap="round" strokeLinejoin="round" aria-hidden>
      {g}
    </svg>
  )
}
