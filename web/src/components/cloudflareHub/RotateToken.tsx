import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { toast } from '@/components/ui/toast'
import { findFeature, ROLL_FEATURE } from '@/lib/cloudflareHub'
import {
  useRollCloudflare,
  type CloudflareCheck,
} from '../../queries/cloudflareHub'

// Rolls the stored token in place; disabled with the exact missing scope when it cannot.
export function RotateToken({
  check,
  canWrite,
  primary = false,
}: Readonly<{
  check: CloudflareCheck
  canWrite: boolean
  primary?: boolean
}>) {
  const { t } = useTranslation('cloudflareHub')
  const roll = useRollCloudflare()
  const [err, setErr] = useState<string | null>(null)
  const feature = findFeature(check, ROLL_FEATURE)
  const allowed = canWrite && feature?.enabled === true
  const reason =
    feature && !feature.enabled && feature.missing_scope
      ? t('needsScope', { scope: feature.missing_scope })
      : undefined
  return (
    <ConfirmAction
      title={t('rotateTitle')}
      consequences={[t('rotateConsequence')]}
      confirmLabel={t('rotateToken')}
      pendingLabel={t('rotating')}
      pending={roll.isPending}
      error={err}
      onOpenChange={() => {
        roll.reset()
        setErr(null)
      }}
      onConfirm={(close) =>
        roll.mutate(undefined, {
          onSuccess: () => {
            toast.add({ type: 'success', title: t('rotated') })
            close()
          },
          onError: (e) => setErr(e.message),
        })
      }
      trigger={(open) => (
        <Button
          type="button"
          size="sm"
          variant={primary ? 'default' : 'outline'}
          disabled={!allowed}
          title={reason}
          onClick={open}
        >
          {t('rotateToken')}
        </Button>
      )}
    />
  )
}

// ref: bf3089fc756d
