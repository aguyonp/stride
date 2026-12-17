import { HeartPulse, LayoutDashboard, Settings, Sparkles, Sun } from 'lucide-react'
import { t, type MessageKey } from '../../i18n'
import { type AriaAttributes, type ComponentType } from 'react'
import { PlanMark } from '../ui/BrandIcon'

export interface NavItem {
  href: string
  label: string
  short: string
  icon: ComponentType<{ className?: string } & Pick<AriaAttributes, 'aria-hidden'>>
  dock: boolean
}

/** The six menus (§14.1). Sessions and Réglages stay out of the mobile dock: Today links to Sessions and Réglages stays in the account menu. */
const item = (href: string, key: 'today' | 'sessions' | 'plan' | 'health' | 'coach' | 'settings', icon: NavItem['icon'], dock: boolean): NavItem => ({
  href,
  icon,
  dock,
  get label() {
    return t(`layout.nav.${key}` as MessageKey)
  },
  get short() {
    return t(`layout.nav.${key}Short` as MessageKey)
  },
})

export const NAV: NavItem[] = [
  item('/', 'today', Sun, true),
  item('/sessions', 'sessions', LayoutDashboard, false),
  item('/plan', 'plan', PlanMark, true),
  item('/health', 'health', HeartPulse, true),
  item('/coach', 'coach', Sparkles, true),
  item('/settings', 'settings', Settings, false),
]

export const isActive = (href: string, path: string) =>
  href === '/sessions' ? path === href || path.startsWith('/activities/') : href === '/' ? path === '/' : path === href || path.startsWith(`${href}/`)
