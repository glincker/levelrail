import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useStatusWebhookAction } from '@/queries/statusPage'
import { ActionError } from './shared'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function ResumeStatusWebhookAction({ feed }: FixActionProps) {
  const { t } = useTranslation('statusFix')
  const resume = useStatusWebhookAction()
  const refresh = useRefreshFeed()
  const allowed = useAbilities().can('root')
  if (!allowed) return null
  return (
    <>
      <Button
        size="sm"
        disabled={resume.isPending || resume.isSuccess}
        aria-label={t('statusWebhook.label', {
          name: feed.params?.name ?? feed.subject,
        })}
        onClick={() => {
          // The item's subject is the webhook id.
          resume.mutate(
            { id: feed.subject, action: 'resume' },
            { onSuccess: refresh },
          )
        }}
      >
        {t('statusWebhook.button')}
      </Button>
      <ActionError error={resume.error} />
    </>
  )
}

// ref: 03cb9896c28d
