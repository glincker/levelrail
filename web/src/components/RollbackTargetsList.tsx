import { useState } from 'react'
import { EmptyState } from '@/components/ui/empty-state'
import { useTranslation } from 'react-i18next'
import { PinGlassIcon, RotateCcwGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '../hooks/useAbilities'
import { useRollbackToDeploy } from '../queries/deployControl'
import { isPendingApproval } from '../queries/deploys'
import type { RollbackTarget } from '../types/deployGate'
import { RollbackImpactPanel } from './RollbackImpactPanel'
import { SectionTitle } from '@/components/ui/typography'
import { RelativeTime } from '@/components/kit/RelativeTime'
import { useRollbackTargets } from '../queries/deployGate'
import { RollbackTargetBadge } from './RollbackTargetBadge'
import { LoadError } from './LoadError'
import { CopyButton } from '@/components/ui/copy-button'

function PinnedRollbackButton({
  appName,
  target,
}: {
  appName: string
  target: RollbackTarget
}) {
  const { t } = useTranslation('deploySafety')
  const { t: tc } = useTranslation('common')
  const { can } = useAbilities()
  const rollback = useRollbackToDeploy(appName)
  const [schemaBlocked, setSchemaBlocked] = useState(false)
  const ref = target.commit_sha?.slice(0, 8) ?? target.deploy_id
  if (!can('deploy')) return null

  return (
    <ConfirmAction
      trigger={(open) => (
        <Button type="button" size="sm" variant="outline" onClick={open}>
          <RotateCcwGlassIcon className="size-5" data-icon="inline-start" />
          {t('rollbackOffer.button', { ref })}
        </Button>
      )}
      title={t('rollbackConfirm.title', { ref })}
      description={t('rollbackConfirm.description')}
      consequences={[t('rollbackConfirm.consequence', { ref })]}
      confirmLabel={t('rollbackConfirm.confirm')}
      pendingLabel={t('rollbackOffer.pending')}
      pending={rollback.isPending}
      confirmDisabled={schemaBlocked}
      error={rollback.error?.message ?? null}
      onOpenChange={(open) => {
        if (!open) rollback.reset()
      }}
      onConfirm={(close) => {
        rollback.mutate(
          { deployId: target.deploy_id },
          {
            onSuccess: (result) => {
              close()
              toast.add({
                title: isPendingApproval(result)
                  ? tc('deployHistory.promotedPending')
                  : tc('deployHistory.promoted'),
                type: 'success',
              })
            },
          },
        )
      }}
    >
      <RollbackImpactPanel
        onBlockedChange={setSchemaBlocked}
        appName={appName}
        targetDeployId={target.deploy_id}
        enabled
      />
    </ConfirmAction>
  )
}

/** RollbackTargetsList shows the releases pinned so image cleanup can never remove them. */
export function RollbackTargetsList({ appName }: { appName: string }) {
  const { t } = useTranslation('deploySafety')
  const { data: targets, isError, error, refetch } = useRollbackTargets(appName)

  return (
    <section className="space-y-2" aria-label={t('targets.title')}>
      <SectionTitle as="h3">{t('targets.title')}</SectionTitle>
      {isError && !targets ? (
        <LoadError error={error} onRetry={() => void refetch()} />
      ) : !targets || targets.length === 0 ? (
        <EmptyState
          kind="no-results"
          icon={<PinGlassIcon className="size-5" aria-hidden="true" />}
          title={t('targets.emptyTitle')}
          description={t('targets.empty')}
        />
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {targets.map((target) => (
            <li
              key={target.deploy_id}
              className="flex flex-wrap items-center gap-2 px-3 py-2 text-sm"
            >
              <PinGlassIcon
                className="size-5 text-muted-foreground"
                aria-hidden="true"
              />
              <span className="font-mono text-xs break-all">
                {target.image}
              </span>
              <CopyButton
                value={target.image}
                variant="ghost"
                aria-label={t('targets.copyImage', { image: target.image })}
              />
              {target.live ? (
                <Badge variant="success">{t('targets.live')}</Badge>
              ) : null}
              <RollbackTargetBadge target={target} />
              <span className="ml-auto text-xs text-muted-foreground">
                {target.deploy_id} &middot;{' '}
                <RelativeTime at={target.pinned_at} />
              </span>
              {!target.live && target.state !== 'gone' ? (
                <PinnedRollbackButton appName={appName} target={target} />
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
