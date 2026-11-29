import { CloudSun, Info, KeyRound } from 'lucide-react'
import { Link } from 'wouter'
import { useGarminBridge, useIntegrations } from '../../api/queries'
import { useQuery } from '@tanstack/react-query'
import { api } from '../../api/client'
import { CorosCard } from '../../components/integrations/CorosCard'
import { GarminCard, StravaCard } from '../../components/integrations/SourceCards'
import { GarminBridgeCard } from '../../components/profile/GarminBridgeCard'
import { HistoryImport } from '../../components/sync/HistoryImport'
import { PageHeader } from '../../components/ui/Misc'
import { Skeleton } from '../../components/ui/Skeleton'
import type { Me } from '../../api/types'
import { t } from '../../i18n'

/**
 * The integrations hub (issue #154): every third-party account, with its own actions.
 *
 * The settings widget only lists what is connected — this page is where the user connects,
 * disconnects, rotates a key, imports a history, or turns the experimental push bridge on. Keeping
 * one home for the actions means the settings section stays a status line instead of a console.
 *
 * The experimental path comes last, as everywhere else in the product.
 */
export function IntegrationsHub({ me }: { me: Me }) {
  const integ = useIntegrations()
  const bridge = useGarminBridge()
  // The COROS card owns its own query; here we only need to know whether a source is connected.
  const coros = useQuery({ queryKey: ['coros'], queryFn: api.coros })

  const anySource = !!integ.data?.garmin.connected || !!integ.data?.strava.connected || coros.data?.state === 'connected'

  return (
    <div className="space-y-5">
      <PageHeader title={t('settings.integrations.hub.title')} subtitle={t('settings.integrations.hub.subtitle')} />

      <section aria-labelledby="sources" className="space-y-3">
        <h2 id="sources" className="text-sm font-semibold text-ink">
          {t('settings.integrations.hub.sources')}
        </h2>
        {!integ.data ? (
          <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
            <Skeleton className="h-48" />
            <Skeleton className="h-48" />
            <Skeleton className="h-48" />
          </div>
        ) : (
          <>
            <div className="grid items-start gap-3 md:grid-cols-2 xl:grid-cols-3">
              <GarminCard g={integ.data.garmin} />
              <StravaCard s={integ.data.strava} />
              <CorosCard />
            </div>
            {anySource && <HistoryImport />}
          </>
        )}
      </section>

      <section aria-labelledby="notes" className="space-y-2">
        <p className="flex items-center gap-2 text-sm text-ink-3" id="notes">
          <KeyRound className="size-4 flex-none" aria-hidden="true" />
          {t('settings.integrations.privacy')}
        </p>
        {integ.data && (
          <p className="flex items-center gap-2 text-sm text-ink-3">
            <CloudSun className="size-4 flex-none" aria-hidden="true" />
            {integ.data.weather.enabled
              ? t('settings.integrations.weatherOn', { provider: integ.data.weather.provider || 'Open-Meteo' })
              : t('settings.integrations.weatherOff')}
          </p>
        )}
      </section>

      {/* The experimental path: its own card, after the stable sources. */}
      <section aria-labelledby="experimental" className="space-y-2">
        <h2 id="experimental" className="text-sm font-semibold text-ink">
          {t('settings.integrations.hub.experimental')}
        </h2>
        <GarminBridgeCard />
        {/* Off by default in a fresh instance: an administrator must be able to find the switch,
            and to understand that nothing is broken. A user never sees this line. */}
        {bridge.data && !bridge.data.available && me.role === 'admin' && (
          <p className="flex items-center gap-2 text-xs text-ink-3">
            <Info className="size-4 flex-none" aria-hidden="true" />
            {t('settings.integrations.bridgeOffAdmin')}{' '}
            <Link href="/admin?tab=system" className="font-medium text-accent underline-offset-2 hover:underline">
              {t('settings.integrations.bridgeOffAdminLink')}
            </Link>
          </p>
        )}
      </section>

      <p className="text-xs text-ink-3">{t('settings.integrations.hub.note')}</p>
    </div>
  )
}
