import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '@/hooks/useAbilities'
import { useDecidePipelineApproval } from '@/queries/pipelines'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

interface Gate {
  name: string
  run: string
  approval: number
  pipeline: string
  number: string
}

export function ApprovePipelineAction({ feed }: FixActionProps) {
  const { name, run, approval, pipeline = '', number = '' } = feed.params ?? {}
  // The server also checks the ability the gate itself asks for.
  return useAbilities().can('deploy') && name && run && approval ? (
    <Decide
      name={name}
      run={run}
      approval={Number(approval)}
      pipeline={pipeline}
      number={number}
    />
  ) : null
}

function Decide({ name, run, approval, pipeline, number }: Readonly<Gate>) {
  const { t } = useTranslation('statusFix')
  const decide = useDecidePipelineApproval(name, run)
  const refresh = useRefreshFeed()
  const [asking, setAsking] = useState<'approved' | 'rejected' | null>(null)
  const rejecting = asking === 'rejected'
  const values = { name, pipeline, number }
  const ask = (decision: 'approved' | 'rejected') => {
    decide.reset()
    setAsking(decision)
  }
  if (decide.isSuccess) {
    return (
      <span role="status" className="text-xs text-muted-foreground">
        {t(
          decide.variables.decision === 'approved'
            ? 'approval.approved'
            : 'approval.rejected',
        )}
      </span>
    )
  }
  return (
    <>
      <Button
        size="sm"
        writeAction
        aria-label={t('approval.approveLabel', values)}
        onClick={() => {
          ask('approved')
        }}
      >
        {t('approval.approve')}
      </Button>
      <Button
        size="sm"
        variant="outline"
        writeAction
        aria-label={t('approval.rejectLabel', values)}
        onClick={() => {
          ask('rejected')
        }}
      >
        {t('approval.reject')}
      </Button>
      <ConfirmDialog
        open={asking !== null}
        onOpenChange={(open) => {
          if (!open) setAsking(null)
        }}
        tone={rejecting ? 'destructive' : 'default'}
        title={t(
          rejecting ? 'approval.rejectTitle' : 'approval.approveTitle',
          values,
        )}
        description={t(
          rejecting ? 'approval.rejectBody' : 'approval.approveBody',
          values,
        )}
        confirmLabel={t(rejecting ? 'approval.reject' : 'approval.approve')}
        pending={decide.isPending}
        error={decide.error?.message}
        onConfirm={() => {
          if (!asking) return
          decide.mutate(
            { approvalId: approval, decision: asking },
            {
              onSuccess: () => {
                setAsking(null)
                refresh()
              },
            },
          )
        }}
      />
    </>
  )
}

// ref: aaae4686afad
