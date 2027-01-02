import { lazy, Suspense, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { RocketGlassIcon } from '@thesvg/ui-react'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { Badge } from '@/components/ui/badge'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { CreateDeployNotifyTargetDialog } from './CreateDeployNotifyTargetDialog'
import { DeleteDeployNotifyTargetDialog } from './DeleteDeployNotifyTargetDialog'
import { useDeployNotifyTargets } from '../queries/deployNotify'
import type { DeployNotifyTarget } from '../types/deployNotify'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { LoadError } from './LoadError'

const ChannelTestButton = lazy(() => import('./ChannelTestButton'))

// Deploy-outcome notifications section for the app detail page (wave-2
// roadmap item #5), wired against GET/POST/DELETE
// /api/v1/apps/{name}/deploy-notify-targets. Sits alongside
// AlertRulesPanel on the same "alerts" route rather than a separate nav
// tab: both panels configure "where does this app send a notification,"
// an operator already on this page understands the boundary between the
// two (threshold/crashloop conditions vs. every deploy finishing) once
// they read each panel's own description, so a second nav item would
// just be one more click to reach a closely related setting.
//
// Same "mask the destination, never print a webhook URL in full" choice
// AlertRulesPanel's own maskNotifyUrl already makes: a Slack/Discord
// incoming-webhook URL embeds a bearer secret in its path.
function maskNotifyUrl(url: string): string {
  try {
    const parsed = new URL(url)
    return `${parsed.host}/••••`
  } catch {
    return '••••'
  }
}

export function DeployNotifyTargetsPanel({ appName }: { appName: string }) {
  const { t } = useTranslation(['alertUi', 'common'])
  const ta = useUntypedNamespaceT('alertSetup')
  const { data, isLoading, isLoadingError, error, refetch } =
    useDeployNotifyTargets(appName)
  const targets = data ?? []
  const columns = useMemo<ResponsiveColumn<DeployNotifyTarget>[]>(
    () => [
      {
        id: 'channel',
        header: t('deployTarget.columnChannel'),
        primary: true,
        cell: (target) => (
          <Badge variant="outline">{target.notify_kind ?? 'generic'}</Badge>
        ),
      },
      {
        id: 'destination',
        header: t('deployTarget.columnDestination'),
        cell: (target) => (
          <span className="block truncate font-mono text-xs text-muted-foreground">
            <ClipReveal text={target.notify_url} />
            {target.notify_url ? maskNotifyUrl(target.notify_url) : '-'}
          </span>
        ),
      },
      {
        id: 'status',
        header: t('deployTarget.columnStatus'),
        cell: (target) =>
          // A deleted channel leaves an enabled row that sends nowhere.
          !target.channel_id && !target.notify_url ? (
            <Badge variant="destructive">{ta('rules.notConfigured')}</Badge>
          ) : target.enabled ? (
            <Badge variant="success">{t('deployTarget.enabled')}</Badge>
          ) : (
            <Badge variant="muted">{t('deployTarget.disabled')}</Badge>
          ),
      },
    ],
    [t, ta],
  )

  return (
    <section className="rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="flex items-center gap-1.5 text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
            <RocketGlassIcon
              className="size-5 text-muted-foreground"
              aria-hidden="true"
            />
            {t('deployTarget.heading')}
          </h2>
          <p className="mt-1 text-xs text-muted-foreground">
            {t('deployTarget.intro')}
          </p>
        </div>
        <CreateDeployNotifyTargetDialog appName={appName} />
      </div>

      <div className="mt-3">
        {isLoading ? (
          <TableSkeleton columnCount={4} rowCount={3} />
        ) : isLoadingError ? (
          <LoadError error={error} onRetry={() => void refetch()} />
        ) : targets.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('deployTarget.empty')}
          </p>
        ) : (
          <ResponsiveTable
            rows={targets}
            columns={columns}
            getRowId={(target) => target.id}
            ariaLabel={t('common:tableLabels.deployNotifyTargets')}
            renderActions={(target) => (
              <span className="flex flex-wrap items-center justify-end gap-2">
                {target.channel_id ? (
                  <Suspense fallback={null}>
                    <ChannelTestButton channelId={target.channel_id} />
                  </Suspense>
                ) : null}
                <DeleteDeployNotifyTargetDialog
                  appName={appName}
                  target={target}
                />
              </span>
            )}
          />
        )}
      </div>
    </section>
  )
}
