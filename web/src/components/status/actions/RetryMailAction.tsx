import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import {
  retryMailCause,
  useMailDelivery,
  type MailCause,
} from '@/queries/mailDelivery'
import { OpenFixPageAction } from './OpenFixPageAction'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RetryMailAction(props: FixActionProps) {
  const app = props.feed.params?.name
  const cause = props.feed.params?.cause as MailCause | undefined
  const can = useAbilities().can('write:sensitive')
  // An older server names no cause, then the mail page is where to retry.
  if (!app || !cause) return <OpenFixPageAction {...props} />
  return can ? <Retry app={app} cause={cause} /> : null
}

function Retry({ app, cause }: Readonly<{ app: string; cause: MailCause }>) {
  const { t } = useTranslation('statusFix')
  const delivery = useMailDelivery([]).data
  const refresh = useRefreshFeed()
  const retry = useMutation({
    meta: { errorToast: false },
    // No ids: every stuck message of this cause, held and last tries left out.
    mutationFn: () => retryMailCause(app, cause, undefined, false),
    onSuccess: refresh,
  })
  if (retry.data) {
    return (
      <span role="status" className="text-xs text-muted-foreground">
        {t('mail.sent', { count: retry.data.changed })}
      </span>
    )
  }
  if (!delivery?.can_act) return null
  return (
    <>
      <Button
        size="sm"
        writeAction
        disabled={retry.isPending}
        aria-label={t('mail.label', { name: app })}
        onClick={() => {
          retry.mutate()
        }}
      >
        {t('mail.button')}
      </Button>
      <ActionError error={retry.error} />
    </>
  )
}

// ref: cad80ca2c00c
