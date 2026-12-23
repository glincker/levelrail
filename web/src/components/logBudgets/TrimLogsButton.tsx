import { useTranslation } from 'react-i18next'
import { ScissorsGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { toast } from '@/components/ui/toast'
import { useTrimLogBudget } from '../../queries/logBudgets'
import { splitBytes } from './format'

/** TrimLogsButton is the Fix for an app over its log budget: it trims the oldest lines now. */
export function TrimLogsButton({ app }: { app: string }) {
  const { t } = useTranslation('logBudgets')
  const trim = useTrimLogBudget(app)
  return (
    <ConfirmAction
      title={t('trimConfirmTitle', { app })}
      consequences={[t('trimConfirmBody')]}
      confirmLabel={t('trimConfirm')}
      pendingLabel={t('trimPending')}
      pending={trim.isPending}
      error={trim.error?.message ?? null}
      onOpenChange={() => trim.reset()}
      onConfirm={(close) =>
        trim.mutate(undefined, {
          onSuccess: (res) => {
            const { n, unit } = splitBytes(res.trimmed_bytes)
            toast.add({
              title: t('trimDone', { count: res.trimmed_lines }),
              description: res.still_over
                ? t('trimStillOver')
                : t('trimFreed', { size: t(`bytes.${unit}`, { n }) }),
              type: 'success',
            })
            close()
          },
        })
      }
      trigger={(open) => (
        <Button type="button" size="sm" variant="outline" onClick={open}>
          <ScissorsGlassIcon size="1.4em" aria-hidden="true" />
          {t('trimNow')}
        </Button>
      )}
    />
  )
}
