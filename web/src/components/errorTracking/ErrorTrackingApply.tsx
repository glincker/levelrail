import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { apiRequest } from '../../lib/apiRequest'
import { appKeys } from '../../queries/apps'
import { errorKeys } from '../../queries/errorTracking'
import { useApiMutation } from '../../queries/useApiMutation'

interface ApplyResult {
  state: string
  redeploy: boolean
  applied: boolean
}

interface ApplyVars {
  preview: boolean
  remove: boolean
  overwrite?: boolean
}

/** ErrorTrackingApply previews the SENTRY_DSN change, then makes it and redeploys. */
export function ErrorTrackingApply({
  app,
  enabled,
}: {
  app: string
  enabled: boolean
}) {
  const { t } = useTranslation('errorTrackingApply')
  const [plan, setPlan] = useState<(ApplyResult & ApplyVars) | null>(null)
  const run = useApiMutation({
    fn: (vars: ApplyVars) =>
      apiRequest<ApplyResult>(
        `/api/v1/apps/${encodeURIComponent(app)}/error-tracking/apply`,
        {
          fallbackMessage: t('failed'),
          method: 'POST',
          body: { ...vars, confirm: true },
        },
      ),
    invalidate: [errorKeys.setup(app), appKeys.detail(app)],
  })
  function ask(remove: boolean) {
    run.mutate(
      { preview: true, remove },
      {
        onSuccess: (res) => {
          setPlan({ ...res, preview: true, remove })
        },
      },
    )
  }
  function confirm() {
    if (!plan) return
    run.mutate(
      {
        preview: false,
        remove: plan.remove,
        overwrite: plan.state === 'user_set',
      },
      {
        onSuccess: () => {
          setPlan(null)
        },
      },
    )
  }
  return (
    <div className="space-y-2">
      {plan ? (
        <div className="space-y-2 rounded-lg border border-border p-3 text-sm">
          <p>{t(`state.${plan.state}`)}</p>
          {plan.redeploy ? (
            <p className="text-muted-foreground">{t('redeploys')}</p>
          ) : null}
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              size="sm"
              disabled={run.isPending}
              onClick={confirm}
            >
              {plan.state === 'user_set' && !plan.remove
                ? t('replace')
                : t('confirm')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => {
                setPlan(null)
              }}
            >
              {t('cancel')}
            </Button>
          </div>
        </div>
      ) : (
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            disabled={run.isPending}
            onClick={() => {
              ask(false)
            }}
          >
            {t('setAndDeploy')}
          </Button>
          {enabled ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={run.isPending}
              onClick={() => {
                ask(true)
              }}
            >
              {t('removeAndDeploy')}
            </Button>
          ) : null}
        </div>
      )}
      {run.error ? <ApiErrorAlert error={run.error} /> : null}
    </div>
  )
}

// ref: 19b0ae15dcd1
