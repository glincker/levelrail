import { formatDateTime } from '@/lib/formatDate'
import { useTranslation } from 'react-i18next'
import { RewindGlassIcon } from '@thesvg/ui-react'
import { Switch } from '@/components/ui/switch'
import {
  useAdvisorAutoApply,
  useSetAdvisorOptOut,
} from '../../queries/advisorAutoApply'

// Compact status of automatic apply for one app; renders nothing while the beta is off.
export function AutoApplyRow({ name }: { name: string }) {
  const { t } = useTranslation('resourceAdvisor')
  const { data } = useAdvisorAutoApply(name)
  const setOptOut = useSetAdvisorOptOut(name)
  if (!data || (!data.enabled && !data.status)) return null
  return (
    <section
      className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3 text-sm"
      data-testid="advisor-auto-apply"
    >
      <div className="flex min-w-0 items-center gap-2">
        <RewindGlassIcon className="size-5" />
        <span className="font-medium">{t('auto.title')}</span>
        <span className="text-muted-foreground">
          {data.enabled ? t('auto.on') : t('auto.off')}
        </span>
        <span className="truncate text-muted-foreground">
          {data.status && data.applied_at
            ? t(`auto.status.${data.status}`, {
                dimension: t(`auto.dimension.${data.dimension ?? 'memory'}`),
                when: formatDateTime(data.applied_at),
              })
            : t('auto.none')}
        </span>
      </div>
      <label className="flex items-center gap-2">
        <span>{t('auto.allow')}</span>
        <Switch
          checked={!data.opt_out}
          disabled={setOptOut.isPending}
          onCheckedChange={(on) => setOptOut.mutate(!on)}
        />
      </label>
      {setOptOut.error ? (
        <p role="alert" className="w-full text-destructive">
          {setOptOut.error.message}
        </p>
      ) : null}
    </section>
  )
}

// ref: 9e720c67f105
