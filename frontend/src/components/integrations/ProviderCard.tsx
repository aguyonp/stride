import type { ReactNode } from 'react'

/**
 * The frame every provider card uses, in the settings and in the integrations hub (§25): an icon, a
 * title, a state badge on the right, then whatever the card needs.
 */
export function ProviderCard({ icon, title, badge, children }: { icon: ReactNode; title: string; badge: ReactNode; children: ReactNode }) {
  return (
    <div className="glass-inset min-w-0 p-4">
      <div className="mb-3 flex items-center justify-between gap-3">
        <p className="flex min-w-0 items-center gap-2.5 font-semibold text-ink">
          <span className="grid size-8 flex-none place-items-center rounded-xl bg-track text-ink-2 [&>svg]:size-4" aria-hidden="true">
            {icon}
          </span>
          <span className="truncate">{title}</span>
        </p>
        {badge}
      </div>
      {children}
    </div>
  )
}
