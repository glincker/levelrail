import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useRefreshMarketplace } from '@/queries/pluginMarketplace'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RefreshPluginSourcesAction({ feed }: FixActionProps) {
  const sourceId = feed.params?.source_id
  if (!useAbilities().can('root') || !sourceId) return null
  return <Refresh sourceId={sourceId} name={feed.params?.name ?? sourceId} />
}

function Refresh({
  sourceId,
  name,
}: Readonly<{ sourceId: string; name: string }>) {
  const { t } = useTranslation('statusFix')
  const refresh = useRefreshMarketplace()
  const done = useRefreshFeed()
  return (
    <>
      <Button
        size="sm"
        disabled={refresh.isPending}
        aria-label={t('pluginSource.label', { name })}
        onClick={() => {
          refresh.mutate(sourceId, { onSuccess: done })
        }}
      >
        {t('pluginSource.button')}
      </Button>
      <ActionError error={refresh.error} />
    </>
  )
}

// ref: 430d107646e1
