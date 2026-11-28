import { Bell, Bot, CloudUpload, Cpu, ExternalLink, Gauge } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'wouter'
import { useIntegrations } from '../../api/queries'
import { CorosCard } from '../../components/integrations/CorosCard'
import { ProviderCard } from '../../components/integrations/ProviderCard'
import { ProviderBadge } from '../../components/profile/ProviderBadge'
import { PageHeader } from '../../components/ui/Misc'
import { Skeleton as SkeletonBox } from '../../components/ui/Skeleton'
import { t } from '../../i18n'
import { fmtWhen } from '../../lib/format'

/**
 * The integrations hub (§25, issue #154): every source and every connected service in one place,
 * grouped by what the user is trying to do. Settings keeps its sections — old links and bookmarks
 * still work — and each card here points at the section that owns the details.
 *
 * A card answers three questions in one glance: is it connected, what does it bring, and where do I
 * act? The experimental or unknown ones come last, as everywhere else in the product.
 */
export function IntegrationsHub() {
  const integ = useIntegrations()

  return (
    <div className="space-y-5">
      <PageHeader title={t('settings.integrations.hub.title')} subtitle={t('settings.integrations.hub.subtitle')} />

      <section aria-labelledby="sources">
        <h2 id="sources" className="mb-2 text-sm font-semibold text-ink">
          {t('settings.integrations.hub.sources')}
        </h2>
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
          {!integ.data ? (
            <>
              <SkeletonBox className="h-48" />
              <SkeletonBox className="h-48" />
              <SkeletonBox className="h-48" />
            </>
          ) : (
            <>
              <LinkCard
                icon={<Gauge />}
                title="Garmin Connect"
                status={integ.data.garmin.status}
                connected={integ.data.garmin.connected}
                line={
                  integ.data.garmin.connected
                    ? t('settings.integrations.hub.garminOn', { when: fmtWhen(integ.data.garmin.lastSyncAt) })
                    : t('settings.integrations.hub.garminOff')
                }
                to="/settings?tab=integrations"
                action={integ.data.garmin.connected ? t('settings.integrations.hub.manage') : t('settings.integrations.hub.connect')}
              />
              <LinkCard
                icon={<Gauge />}
                title="Strava"
                status={integ.data.strava.status}
                connected={integ.data.strava.connected}
                unavailable={!integ.data.strava.available}
                line={t('settings.integrations.hub.stravaLine')}
                to="/settings?tab=integrations"
                action={integ.data.strava.connected ? t('settings.integrations.hub.manage') : t('settings.integrations.hub.connect')}
              />
              <CorosCard compact />
            </>
          )}
        </div>
      </section>

      <section aria-labelledby="services">
        <h2 id="services" className="mb-2 text-sm font-semibold text-ink">
          {t('settings.integrations.hub.services')}
        </h2>
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
          <LinkCard
            icon={<Cpu />}
            title={t('settings.integrations.hub.mcp')}
            line={t('settings.integrations.hub.mcpLine')}
            to="/settings?tab=mcp"
            action={t('settings.integrations.hub.open')}
          />
          <LinkCard
            icon={<Bell />}
            title={t('settings.integrations.hub.notifications')}
            line={t('settings.integrations.hub.notificationsLine')}
            to="/settings?tab=notifications"
            action={t('settings.integrations.hub.open')}
          />
          <LinkCard
            icon={<Bot />}
            title={t('settings.integrations.hub.ai')}
            line={t('settings.integrations.hub.aiLine')}
            to="/settings?tab=ia"
            action={t('settings.integrations.hub.open')}
          />
          <LinkCard
            icon={<CloudUpload />}
            title={t('settings.integrations.hub.backups')}
            line={t('settings.integrations.hub.backupsLine')}
            to="/settings?tab=sauvegarde"
            action={t('settings.integrations.hub.open')}
          />
        </div>
      </section>

      <p className="text-xs text-ink-3">{t('settings.integrations.hub.note')}</p>
    </div>
  )
}

/** One provider that lives entirely in the settings: the hub shows its state and sends the user there. */
function LinkCard(props: {
  icon: ReactNode
  title: string
  line: string
  to: string
  action: string
  status?: 'ok' | 'error' | 'disconnected'
  connected?: boolean
  unavailable?: boolean
}) {
  return (
    <ProviderCard
      icon={props.icon}
      title={props.title}
      badge={
        props.unavailable ? (
          <span className="chip border border-line bg-track text-ink-3">{t('settings.integrations.unavailableChip')}</span>
        ) : props.status ? (
          <ProviderBadge status={props.status} connected={Boolean(props.connected)} />
        ) : null
      }
    >
      <p className="text-sm text-ink-3">{props.line}</p>
      <Link href={props.to} className="btn btn-ghost mt-3">
        <ExternalLink className="size-4" aria-hidden="true" />
        {props.action}
      </Link>
    </ProviderCard>
  )
}
