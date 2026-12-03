import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { formatDate } from '../../lib/format'
import { useRotationOverview } from '../../queries/secretRotation'
import type { SharedEnvScope } from '../../queries/sharedEnv'
import { useRotateSharedEnvSecret } from '../../queries/sharedEnvRotation'
import { RotateValueDialog } from './RotateValueDialog'
import { RotationStatusBadge } from './SecretRotationSection'

// Rotate action and policy summary for one secret shared variable. The policy
// list is root only, so others see it only after rotating in this session.
export function SharedSecretRotation({
  scope,
  id,
  secretKey,
}: {
  scope: SharedEnvScope
  id: string
  secretKey: string
}) {
  const { t } = useTranslation('secretRotation')
  const overview = useRotationOverview()
  const rotate = useRotateSharedEnvSecret(scope, id, secretKey)
  const [open, setOpen] = useState(false)
  const policy =
    overview.data?.find(
      (p) => p.app === `shared:${scope}:${id}` && p.key === secretKey,
    ) ?? rotate.data
  const unknown = t('unknownDate')

  return (
    <span className="flex flex-wrap items-center justify-end gap-2">
      {policy ? (
        <>
          <span className="text-xs text-muted-foreground">
            {t('policySummary', { days: policy.interval_days })}
            {` · ${t('columns.nextDue')}: ${formatDate(policy.next_due_at, unknown)}`}
            {policy.previous_expires_at
              ? ` · ${t('rotateValue.graceUntil', { date: formatDate(policy.previous_expires_at, unknown) })}`
              : ''}
          </span>
          <RotationStatusBadge policy={policy} />
          {policy.last_error ? (
            <span role="alert" className="text-xs text-destructive">
              {policy.last_error}
            </span>
          ) : null}
        </>
      ) : null}
      <Button
        type="button"
        size="sm"
        variant="outline"
        writeAction
        aria-label={t('shared.rotateLabel', { key: secretKey })}
        onClick={() => {
          setOpen(true)
        }}
      >
        {policy?.state === 'restart_failed'
          ? t('actions.retry')
          : t('actions.rotate')}
      </Button>
      <RotateValueDialog
        open={open}
        onOpenChange={(next) => {
          if (!next) rotate.reset()
          setOpen(next)
        }}
        title={t('rotateValue.title', { key: secretKey })}
        description={t('shared.description', { key: secretKey })}
        consequences={[
          t('shared.consequenceRestart'),
          t('shared.consequenceRetry'),
          t('rotateValue.consequenceAudit'),
        ]}
        valueLabel={t('rotateValue.valueLabel')}
        valueHint={t('rotateValue.valueHint')}
        pending={rotate.isPending}
        error={rotate.error ? rotate.error.message : null}
        onSubmit={(value) => {
          rotate.mutate(value, {
            onSuccess: () => {
              setOpen(false)
              toast.add({
                title: t('shared.toast', { key: secretKey }),
                type: 'success',
              })
            },
          })
        }}
      />
    </span>
  )
}

// ref: 9a7dd9f28395
