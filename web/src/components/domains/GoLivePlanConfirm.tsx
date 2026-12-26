import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ApiError } from '../../lib/apiError'
import { useShownGoLivePlan, type useRunGoLive } from '../../queries/goLive'

// The apply sends the hash of exactly the plan rendered here.
export function GoLivePlanConfirm({
  app,
  domain,
  run,
}: {
  app: string
  domain: string
  run: ReturnType<typeof useRunGoLive>
}) {
  const { t } = useTranslation('domains')
  const { t: tAttach } = useTranslation('domainAttach')
  const plan = useShownGoLivePlan(app, domain)
  const hash = plan.data?.plan_hash
  const rows = (plan.data?.dns ?? []).filter((d) => d.record)
  const changed =
    run.error instanceof ApiError &&
    run.error.status === 409 &&
    /plan changed/.test(run.error.message)

  if (run.isSuccess) return null

  return (
    <div className="space-y-2">
      {run.isError ? (
        <p className="text-sm text-tone-danger" role="alert">
          {changed
            ? tAttach('route.changed')
            : t('addWizard.step2.applyFailed', { message: run.error.message })}
        </p>
      ) : null}
      {plan.isError ? (
        <p className="text-sm text-tone-danger" role="alert">
          {plan.error.message}
        </p>
      ) : null}
      {plan.isPending ? (
        <p className="text-sm text-muted-foreground" aria-live="polite">
          {tAttach('checking')}
        </p>
      ) : null}
      {plan.data ? (
        <div className="space-y-1 text-xs">
          <p className="font-medium">{tAttach('planTitle')}</p>
          {rows.length === 0 ? (
            <p className="text-muted-foreground">
              {tAttach('noRecordChanges')}
            </p>
          ) : null}
          {rows.map((d) => (
            <div key={d.domain} className="font-mono break-all">
              <p>
                {d.record?.type} {d.record?.name} {'->'} {d.record?.value}
              </p>
              {d.replaced?.map((r) => (
                <p
                  key={`${r.type} ${r.value}`}
                  className="text-muted-foreground"
                >
                  {tAttach('route.old')} {r.type} {r.name} {'->'} {r.value}
                </p>
              ))}
              {d.message ? (
                <p className="font-sans text-muted-foreground">{d.message}</p>
              ) : null}
            </div>
          ))}
        </div>
      ) : null}
      <Button
        type="button"
        disabled={!hash || plan.isFetching || run.isPending}
        onClick={() => {
          if (!hash) return
          run.mutate(
            { plan_hash: hash },
            // Show what would be written now before the next try.
            { onError: () => void plan.refetch() },
          )
        }}
      >
        {run.isPending
          ? t('addWizard.step2.applying')
          : t('addWizard.step2.apply')}
      </Button>
    </div>
  )
}

// ref: 0c745948b1cb
