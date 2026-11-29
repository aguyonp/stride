import { LayoutGrid, Plug } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { api } from '../../api/client'
import { useIntegrations } from '../../api/queries'
import { BrandIcon } from '../../components/ui/BrandIcon'
import { Skeleton } from '../../components/ui/Skeleton'
import { fmtWhen } from '../../lib/format'
import { Link } from 'wouter'
import { t } from '../../i18n'
import { Section } from './Section'
import { ErrorView } from '../StateViews'

/**
 * The settings widget answers one question — *what is connected right now* — and nothing else.
 *
 * Every action (connect, disconnect, key, push bridge, history import) lives on `/integrations`:
 * a settings section that also carried three forms read like a console, and pushed the only piece
 * of information worth reading off the page.
 */
export function IntegrationsSection() {
  const integ = useIntegrations()
  const coros = useQuery({ queryKey: ['coros'], queryFn: api.coros })

  const sources = [
    { key: 'garmin', icon: <BrandIcon brand="garmin" />, label: 'Garmin Connect', connected: !!integ.data?.garmin.connected, lastSync: integ.data?.garmin.lastSyncAt ?? null },
    { key: 'strava', icon: <BrandIcon brand="strava" />, label: 'Strava', connected: !!integ.data?.strava.connected, lastSync: integ.data?.strava.lastSyncAt ?? null },
    { key: 'coros', icon: <BrandIcon brand="coros" />, label: 'COROS', connected: coros.data?.state === 'connected', lastSync: coros.data?.lastSync ?? null },
  ]
  const connected = sources.filter((s) => s.connected)
  const loading = !integ.data && !integ.isError

  return (
    <Section
      id="integrations"
      title={t('settings.integrations.title')}
      icon={<Plug />}
      description={t('settings.integrations.listDescription')}
      actions={
        <Link href="/integrations" className="btn btn-ghost h-9 px-3 text-sm">
          <LayoutGrid className="size-4" aria-hidden="true" />
          {t('settings.integrations.hub.openHub')}
        </Link>
      }
    >
      {integ.isError ? (
        <ErrorView error={integ.error} onRetry={() => void integ.refetch()} title={t('settings.integrations.unavailable')} />
      ) : loading ? (
        <Skeleton className="h-16" />
      ) : connected.length === 0 ? (
        <p className="text-sm text-ink-3">{t('settings.integrations.listEmpty')}</p>
      ) : (
        <ul className="divide-y divide-line/60">
          {connected.map((s) => (
            <li key={s.key} className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0">
              <span className="grid size-8 flex-none place-items-center rounded-xl bg-track text-ink-2 [&>svg]:size-4" aria-hidden="true">
                {s.icon}
              </span>
              <span className="min-w-0 flex-1 truncate text-sm font-medium text-ink">{s.label}</span>
              <span className="flex-none text-xs text-ink-3">
                {s.lastSync ? t('settings.integrations.listLastSync', { when: fmtWhen(s.lastSync) }) : t('settings.integrations.listConnected')}
              </span>
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}
