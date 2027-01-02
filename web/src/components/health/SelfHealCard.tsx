import { useTranslation } from 'react-i18next'
import { isHiddenError } from '@/lib/attentionIncomplete'
import { LoadError } from '@/components/LoadError'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { useSelfHeal, useSetSelfHeal } from '../../queries/selfHeal'

/** Inherit, on or off switch for the reconciler's automatic repairs. */
export function SelfHealCard({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('settingsKit')
  const { data, error, refetch } = useSelfHeal(app)
  const set = useSetSelfHeal(app)
  if (!data) {
    if (!error || isHiddenError(error)) return null
    return (
      <LoadError
        title={t('healthPage.selfHeal.title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  return (
    <section
      aria-labelledby="health-self-heal"
      className="flex flex-wrap items-center gap-3 rounded-lg border border-border bg-card p-3"
    >
      <div className="min-w-0 flex-1 basis-52">
        <h2 id="health-self-heal" className="text-sm font-semibold">
          {t('healthPage.selfHeal.title')}
        </h2>
        <p className="text-sm text-muted-foreground">
          {t(
            data.enabled
              ? 'healthPage.selfHeal.enabled'
              : 'healthPage.selfHeal.disabled',
          )}{' '}
          {t(`healthPage.selfHeal.source.${data.source}`)}
        </p>
        {set.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {set.error.message}
          </p>
        ) : null}
      </div>
      <SegmentedControl
        aria-label={t('healthPage.selfHeal.title')}
        value={data.override}
        disabled={set.isPending}
        onValueChange={(value) => set.mutate(value)}
        options={[
          { value: 'inherit', label: t('healthPage.selfHeal.inherit') },
          { value: 'on', label: t('healthPage.selfHeal.on') },
          { value: 'off', label: t('healthPage.selfHeal.off') },
        ]}
      />
    </section>
  )
}

// ref: 0b9a308701a2
