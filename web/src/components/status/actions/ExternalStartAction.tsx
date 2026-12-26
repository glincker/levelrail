import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useRunExternalApp } from '@/queries/externalApps'
import { ActionError } from './shared'
import { useRefreshFeed } from './useRefreshFeed'
import type { FixActionProps } from './shared'

export function ExternalStartAction({ feed }: FixActionProps) {
  const { t } = useTranslation('wireActions')
  const app = feed.params?.app ?? feed.subject
  const allowed = useAbilities().can('root')
  const run = useRunExternalApp(app)
  const refresh = useRefreshFeed()
  if (!allowed) return null
  return (
    <>
      <Button
        size="sm"
        writeAction
        disabled={run.isPending || run.isSuccess}
        aria-label={t('start.label', { name: app })}
        onClick={() => {
          run.mutate('start', { onSuccess: refresh })
        }}
      >
        {t('start.button')}
      </Button>
      {run.isSuccess ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('start.started')}
        </span>
      ) : null}
      <ActionError error={run.error} />
    </>
  )
}

// ref: 16e921650490
