import { useTranslation } from 'react-i18next'
import { PowerGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { useSetRuntimeSetting } from '@/queries/runtimeSettings'
import { DNS_QUERY_LOG_SETTING } from '@/queries/querySurface'

/** QuerySourceOff says a source is off and offers the one action that turns it on. */
export function QuerySourceOff({ onEnabled }: { onEnabled?: () => void }) {
  const { t } = useTranslation('query')
  const set = useSetRuntimeSetting()
  return (
    <div className="flex flex-col gap-2">
      <EmptyState
        kind="permission"
        icon={<PowerGlassIcon size="1.4em" />}
        title={t('off.dns.title')}
        description={t('off.dns.body')}
        action={
          <Button
            size="sm"
            disabled={set.isPending}
            onClick={() =>
              set.mutate(
                { key: DNS_QUERY_LOG_SETTING, value: true },
                { onSuccess: onEnabled },
              )
            }
          >
            {set.isPending ? t('off.enabling') : t('off.dns.action')}
          </Button>
        }
      />
      {set.isError ? (
        <p role="alert" className="text-sm text-tone-danger">
          {t('off.error')}
        </p>
      ) : null}
    </div>
  )
}

// ref: a89d02bb1594
