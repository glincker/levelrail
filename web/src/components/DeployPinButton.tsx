import { useTranslation } from 'react-i18next'
import { PinGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { useCanDeploy } from '../hooks/useCanDeploy'
import { useDeployPin } from '../queries/deployPin'
import type { DeployAttempt } from '../types/deployAttempt'

export function DeployPinnedBadge() {
  const { t } = useTranslation('deployDetail')
  return (
    <Badge variant="muted" className="shrink-0" title={t('pin.hint')}>
      {t('pin.badge')}
    </Badge>
  )
}

/** Keeps a release through cleanup; not offered for a deploy that did not succeed. */
export function DeployPinButton({
  appName,
  attempt,
}: Readonly<{ appName: string; attempt: DeployAttempt }>) {
  const { t } = useTranslation('deployDetail')
  const allowed = useCanDeploy()
  const save = useDeployPin(appName, attempt.id)
  const pinned = attempt.pinned === true
  if (!allowed || (attempt.status !== 'succeeded' && !pinned)) return null
  const label = pinned ? t('pin.unpin') : t('pin.pin')
  return (
    <Button
      variant="ghost"
      size="icon-xs"
      writeAction
      aria-label={label}
      aria-pressed={pinned}
      title={label}
      disabled={save.isPending}
      onClick={() =>
        save.mutate(!pinned, {
          onError: (error) =>
            toast.add({
              title: t('pin.error'),
              description: error.message,
              type: 'error',
            }),
        })
      }
    >
      <PinGlassIcon
        className={cn('size-5', pinned && 'text-tone-info')}
        aria-hidden="true"
      />
    </Button>
  )
}

// ref: b0e6791812a5
