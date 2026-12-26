import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { useCloudAccountActions } from '../../hooks/useCloudAccountActions'
import { formatMoney, spendBanner, spendLines } from '../../lib/cloudSpend'
import { formatAbsoluteTime } from '../../lib/relativeTime'
import {
  SpendRefreshLimited,
  useCloudSpend,
  useRefreshCloudSpend,
} from '../../queries/cloudAccounts'
import type { CloudProviderBudget } from '../../types/cloudAccounts'

function messageOf(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}

export function CloudSpendCard({ accountId }: Readonly<{ accountId: string }>) {
  const { t, i18n } = useTranslation('cloudAccounts')
  const actions = useCloudAccountActions(accountId)
  const spend = useCloudSpend(accountId, actions.viewSpend)
  const refresh = useRefreshCloudSpend(accountId)
  if (!actions.viewSpend) return null
  const r = spend.data
  const banner = r ? spendBanner(r) : null
  const limited =
    refresh.error instanceof SpendRefreshLimited ? refresh.error : null
  const asOf = r?.data_as_of ?? r?.fetched_at

  return (
    <section
      aria-labelledby="cloud-account-spend"
      className="space-y-2 rounded-lg border border-border p-3"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h3 id="cloud-account-spend" className="text-sm font-semibold">
          {t('spend.title')}
        </h3>
        {r?.estimated ? (
          <span className="rounded-md bg-muted px-1.5 py-0.5 text-xs">
            {t('spend.estimated')}
          </span>
        ) : null}
        <Button
          size="sm"
          variant="outline"
          className="ml-auto"
          disabled={refresh.isPending}
          onClick={() => {
            refresh.mutate()
          }}
        >
          {t('spend.refresh')}
        </Button>
      </div>
      {spend.isPending ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('section.loading')}
        </p>
      ) : null}
      {spend.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {messageOf(spend.error)}
        </p>
      ) : null}
      {banner && r ? (
        <Banner variant="warning" title={t(`spend.state.${banner}`)}>
          {r.fix_hint ?? t(`spend.hint.${banner}`)}
        </Banner>
      ) : null}
      {r && !banner ? (
        <>
          {r.totals.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('spend.none')}</p>
          ) : (
            <ul className="flex flex-wrap gap-x-6 gap-y-1">
              {spendLines(r.totals, i18n.language).map((l) => (
                <li key={l.currency} className="text-sm">
                  <span className="text-lg font-semibold tabular-nums">
                    {l.text}
                  </span>{' '}
                  <span className="text-xs text-muted-foreground">
                    {t('spend.monthToDate', { currency: l.currency })}
                  </span>
                </li>
              ))}
            </ul>
          )}
          {r.forecast ? (
            <p className="text-sm">
              {t('spend.forecast', {
                amount: formatMoney(
                  r.forecast.amount,
                  r.forecast.currency,
                  i18n.language,
                ),
              })}
            </p>
          ) : null}
          {r.budgets && r.budgets.length > 0 ? (
            <ProviderBudgets budgets={r.budgets} />
          ) : null}
          {r.stale ? (
            <p className="text-xs text-muted-foreground">{t('spend.stale')}</p>
          ) : null}
        </>
      ) : null}
      {asOf ? (
        <p className="text-xs text-muted-foreground">
          {t('spend.dataAge', { time: formatAbsoluteTime(asOf) })}
        </p>
      ) : null}
      {limited ? (
        <p role="status" className="text-xs text-muted-foreground">
          {limited.retryAfterSeconds === null
            ? t('spend.limited')
            : t('spend.limitedIn', { seconds: limited.retryAfterSeconds })}
        </p>
      ) : null}
      {refresh.isError && !limited ? (
        <p role="alert" className="text-xs text-destructive">
          {messageOf(refresh.error)}
        </p>
      ) : null}
    </section>
  )
}

function ProviderBudgets({
  budgets,
}: Readonly<{ budgets: CloudProviderBudget[] }>) {
  const { t, i18n } = useTranslation('cloudAccounts')
  const money = (v: number, c: string) => formatMoney(v, c, i18n.language)
  return (
    <div className="space-y-1">
      <h4 className="text-xs font-medium text-muted-foreground">
        {t('spend.budgetsTitle')}
      </h4>
      <ul className="space-y-2">
        {budgets.map((b) => {
          const percent =
            b.amount > 0 ? Math.round((b.actual_spend / b.amount) * 100) : 0
          return (
            <li key={b.id || b.name} className="space-y-1 text-xs">
              <div className="flex flex-wrap justify-between gap-x-3">
                <span className="font-medium break-all">{b.name}</span>
                <span className="tabular-nums text-muted-foreground">
                  {t('spend.budgetUsage', {
                    used: money(b.actual_spend, b.currency),
                    limit: money(b.amount, b.currency),
                  })}
                </span>
              </div>
              <Progress
                value={Math.min(percent, 100)}
                aria-label={t('spend.budgetBar', { name: b.name, percent })}
              />
              {b.amount > 0 && b.forecasted_spend > b.amount ? (
                <p className="text-tone-danger-fg">{t('spend.budgetOver')}</p>
              ) : null}
            </li>
          )
        })}
      </ul>
    </div>
  )
}
