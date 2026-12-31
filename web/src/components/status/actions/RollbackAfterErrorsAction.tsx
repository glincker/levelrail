import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ProtectedEnvironmentNotice } from '@/components/ProtectedEnvironmentNotice'
import { useAbilities } from '@/hooks/useAbilities'
import { formatDateTime } from '@/lib/formatDate'
import { useRollbackToDeploy } from '@/queries/deployControl'
import { useRollbackTargets } from '@/queries/deployGate'
import { isPendingApproval } from '@/queries/deploys'
import { appDetailQueryOptions } from '@/queries/apps'
import { useProtectedEnvironment } from '@/queries/environments'
import type { RollbackTarget } from '@/types/deployGate'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RollbackAfterErrorsAction({ feed }: FixActionProps) {
  const app = feed.params?.name ?? feed.subject
  return useAbilities().can('deploy') ? <Rollback app={app} /> : null
}

const releaseName = (r: RollbackTarget) =>
  r.commit_sha?.slice(0, 8) ?? r.deploy_id

const liveAt = (r: RollbackTarget) =>
  Date.parse(r.last_live_at ?? r.deployed_at ?? '')

// The usable release live most recently before this one; none when a time is unknown.
function previousRelease(targets: RollbackTarget[]) {
  const liveSince = Math.max(...targets.filter((r) => r.live).map(liveAt))
  if (!Number.isFinite(liveSince)) return undefined
  return targets
    .filter(
      (r) =>
        !r.live &&
        r.state !== 'gone' &&
        r.present !== false &&
        liveAt(r) < liveSince,
    )
    .sort((a, b) => liveAt(b) - liveAt(a))[0]
}

function Rollback({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('statusFix')
  const targets = useRollbackTargets(app)
  const rollback = useRollbackToDeploy(app)
  const refresh = useRefreshFeed()
  // Held from the click, so the confirmed release is the one that was named.
  const [chosen, setChosen] = useState<RollbackTarget | null>(null)
  const [ack, setAck] = useState(false)
  const detail = useQuery({
    ...appDetailQueryOptions(app),
    enabled: chosen !== null,
  })
  // The server refuses a protected environment's rollback without confirm.
  const env = useProtectedEnvironment(detail.data ?? {})
  const needsAck = env?.protected === true
  const previous = previousRelease(targets.data ?? [])
  if (!previous && !chosen) return null
  return (
    <>
      <Button
        size="sm"
        aria-label={t('rollback.label', { name: app })}
        disabled={rollback.isPending || rollback.isSuccess}
        onClick={() => {
          rollback.reset()
          setAck(false)
          setChosen(previous ?? null)
        }}
      >
        {t('rollback.button')}
      </Button>
      {rollback.isSuccess ? (
        <span role="status" className="text-xs text-muted-foreground">
          {rollback.data && isPendingApproval(rollback.data)
            ? t('rollback.pending')
            : t('rollback.started')}
        </span>
      ) : null}
      {chosen ? (
        <ConfirmDialog
          open
          onOpenChange={(next) => {
            if (!next) setChosen(null)
          }}
          title={t('rollback.confirmTitle', {
            name: app,
            release: releaseName(chosen),
          })}
          description={t('rollback.confirmBody', {
            image: chosen.image,
            date: formatDateTime(new Date(liveAt(chosen))),
          })}
          confirmLabel={t('rollback.button')}
          pending={rollback.isPending}
          error={rollback.error?.message}
          confirmDisabled={detail.data === undefined || (needsAck && !ack)}
          onConfirm={() => {
            rollback.mutate(
              { deployId: chosen.deploy_id, confirm: ack },
              {
                onSuccess: () => {
                  setChosen(null)
                  refresh()
                },
              },
            )
          }}
        >
          {env && needsAck ? (
            <ProtectedEnvironmentNotice
              id={`status-rollback-ack-${app}`}
              environmentName={env.name}
              acknowledged={ack}
              onAcknowledgedChange={setAck}
            />
          ) : null}
        </ConfirmDialog>
      ) : null}
      {targets.error ? (
        <LoadError
          error={targets.error}
          onRetry={() => void targets.refetch()}
        />
      ) : null}
    </>
  )
}

// ref: 1f6c857e3ea9
