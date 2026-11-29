import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, PlugZap, RefreshCw, Unplug } from 'lucide-react'
import { useState } from 'react'
import { api } from '../../api/client'
import type { CorosStatus } from '../../api/types'
import { t } from '../../i18n'
import { fmtDateTime, fmtWhen } from '../../lib/format'
import { BrandIcon } from '../ui/BrandIcon'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { KeyValue } from '../ui/Misc'
import { useToast } from '../ui/Toast'
import { ProviderCard } from './ProviderCard'
import { ProviderBadge } from '../profile/ProviderBadge'

/**
 * COROS through its official MCP server (§25, issue #154).
 *
 * The sign-in leaves the app: COROS authorizes Stride on its own page and sends the browser back to
 * `/api/integrations/coros/callback`. Nothing here sees a credential — only a state, an account name
 * and a last-sync date.
 *
 * The card says « non vérifié sur compte réel » on purpose: the flow is implemented from COROS'
 * published contract, and no real watch has confirmed the answers yet.
 */
export function CorosCard({ compact = false }: { compact?: boolean }) {
  const { toast } = useToast()
  const queryClient = useQueryClient()
  const [confirmOpen, setConfirmOpen] = useState(false)
  const status = useQuery({ queryKey: ['coros'], queryFn: api.coros })
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['coros'] })

  const connect = useMutation({
    mutationFn: api.corosConnect,
    onSuccess: ({ url }) => {
      // Refetch before leaving, so the card is already right when the browser comes back.
      refresh()
      // A full navigation, not a popup: the OAuth page is COROS' own.
      window.location.assign(url)
    },
    onError: (e: Error) => toast({ tone: 'error', title: t('settings.integrations.coros.connectFailed'), description: e.message }),
  })

  const sync = useMutation({
    mutationFn: () => api.corosSync(),
    onSuccess: (result) => {
      refresh()
      if (result.failures?.length) {
        toast({ tone: 'error', title: result.message, description: result.failures.join(' · ') })
      } else {
        toast({ title: result.message })
      }
    },
    onError: (e: Error) => toast({ tone: 'error', title: t('settings.integrations.coros.syncFailed'), description: e.message }),
  })

  const disconnect = useMutation({
    mutationFn: api.disconnectCoros,
    onSuccess: () => {
      setConfirmOpen(false)
      refresh()
      toast({ title: t('settings.integrations.coros.disconnected') })
    },
    onError: (e: Error) => toast({ tone: 'error', title: t('settings.integrations.coros.disconnectFailed'), description: e.message }),
  })

  const data: CorosStatus | undefined = status.data
  const connected = data?.state === 'connected'
  const expired = data?.state === 'expired'

  return (
    <ProviderCard
      icon={<BrandIcon brand="coros" />}
      title="COROS"
      badge={
        !data ? (
          <span className="chip border border-line bg-track text-ink-3">…</span>
        ) : !data.available ? (
          <span className="chip border border-line bg-track text-ink-3">{t('settings.integrations.unavailableChip')}</span>
        ) : (
          <ProviderBadge status={connected ? 'ok' : expired ? 'error' : 'disconnected'} connected={connected} />
        )
      }
    >
      {!data ? (
        <p className="text-sm text-ink-3">{t('settings.integrations.coros.loading')}</p>
      ) : !data.available ? (
        <p className="text-sm text-ink-3">{t('settings.integrations.coros.unavailable')}</p>
      ) : connected || expired ? (
        <>
          <KeyValue
            items={[
              [t('settings.integrations.coros.account'), <span className="font-mono">{data.account ?? 'COROS'}</span>],
              [t('settings.integrations.coros.lastSync'), data.lastSync ? fmtWhen(data.lastSync) : t('settings.integrations.never')],
              ...(data.expiresAt ? ([[t('settings.integrations.coros.expires'), fmtDateTime(data.expiresAt)]] as [string, string][]) : []),
            ]}
          />
          {data.lastError && (
            <p className="mt-2 text-xs text-danger" role="alert">
              {data.lastError}
            </p>
          )}
          <div className="mt-4 flex flex-wrap gap-2">
            {connected ? (
              <button type="button" className="btn btn-ghost" onClick={() => sync.mutate()} disabled={sync.isPending}>
                {sync.isPending ? <Loader2 className="size-4 animate-spin" aria-hidden="true" /> : <RefreshCw className="size-4" aria-hidden="true" />}
                {t('settings.integrations.coros.sync')}
              </button>
            ) : (
              <button type="button" className="btn btn-primary" onClick={() => connect.mutate()} disabled={connect.isPending}>
                {connect.isPending ? <Loader2 className="size-4 animate-spin" aria-hidden="true" /> : <PlugZap className="size-4" aria-hidden="true" />}
                {t('settings.integrations.coros.reconnect')}
              </button>
            )}
            <button type="button" className="btn btn-danger" onClick={() => setConfirmOpen(true)}>
              <Unplug className="size-4" aria-hidden="true" />
              {t('settings.integrations.disconnect')}
            </button>
          </div>
        </>
      ) : (
        <>
          <p className="text-sm text-ink-3">{t('settings.integrations.coros.pitch')}</p>
          <button type="button" className="btn btn-ghost mt-3" onClick={() => connect.mutate()} disabled={connect.isPending}>
            {connect.isPending ? <Loader2 className="size-4 animate-spin" aria-hidden="true" /> : <PlugZap className="size-4" aria-hidden="true" />}
            {t('settings.integrations.coros.connect')}
          </button>
        </>
      )}

      {!compact && <p className="mt-3 text-xs text-ink-3">{t('settings.integrations.coros.note')}</p>}

      <ConfirmDialog
        open={confirmOpen}
        onClose={() => setConfirmOpen(false)}
        title={t('settings.integrations.coros.disconnectTitle')}
        message={<p>{t('settings.integrations.coros.disconnectBody')}</p>}
        confirmLabel={t('settings.integrations.disconnect')}
        danger
        busy={disconnect.isPending}
        onConfirm={() => disconnect.mutate()}
      />
    </ProviderCard>
  )
}
