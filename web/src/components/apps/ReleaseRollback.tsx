import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { RotateCcwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { RoleGate } from '@/components/ui/RoleGate'
import { toast } from '@/components/ui/toast'
import { appDetailQueryOptions } from '../../queries/apps'
import { useRollbackToDeploy } from '../../queries/deployControl'
import { isPendingApproval } from '../../queries/deploys'
import { useProtectedEnvironment } from '../../queries/environments'
import type { BadReleaseReport } from '../../types/badRelease'
import { ProtectedEnvironmentNotice } from '../ProtectedEnvironmentNotice'
import { releaseLabel } from '../../lib/releaseLabel'

/** Rolls back to the candidate through the app's existing digest rollback and confirm. */
export function ReleaseRollback({
  name,
  candidate,
}: {
  name: string
  candidate: NonNullable<BadReleaseReport['rollback_candidate']>
}) {
  const { t } = useTranslation('badRelease')
  const rollback = useRollbackToDeploy(name)
  const [open, setOpen] = useState(false)
  const [ack, setAck] = useState(false)
  const { data: app } = useQuery(appDetailQueryOptions(name))
  const env = useProtectedEnvironment(app ?? {})
  const needsAck = env?.protected === true
  const target = releaseLabel(candidate)

  return (
    <>
      <RoleGate ability="deploy">
        <Button
          type="button"
          size="sm"
          variant="destructive"
          writeAction
          onClick={() => {
            rollback.reset()
            setAck(false)
            setOpen(true)
          }}
        >
          <RotateCcwGlassIcon size="1.4em" aria-hidden="true" />
          {t('rollback.button', { target })}
        </Button>
      </RoleGate>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('rollback.title')}
        consequences={[t('rollback.consequence', { target })]}
        confirmLabel={t('rollback.confirm')}
        pendingLabel={t('rollback.pending')}
        tone="destructive"
        pending={rollback.isPending}
        confirmDisabled={app === undefined || (needsAck && !ack)}
        error={rollback.error?.message ?? null}
        onConfirm={() => {
          rollback.mutate(
            { deployId: candidate.deploy_id, confirm: ack },
            {
              onSuccess: (result) => {
                setOpen(false)
                toast.add({
                  title: t(
                    isPendingApproval(result)
                      ? 'rollback.awaiting'
                      : 'rollback.started',
                  ),
                  type: 'success',
                })
              },
            },
          )
        }}
      >
        {env && needsAck ? (
          <ProtectedEnvironmentNotice
            id="bad-release-ack"
            environmentName={env.name}
            acknowledged={ack}
            onAcknowledgedChange={setAck}
          />
        ) : null}
      </ConfirmDialog>
    </>
  )
}

// ref: 21a5ede01485
