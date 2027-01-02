import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { LoadError } from '@/components/LoadError'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Progress } from '@/components/ui/progress'
import { useAbilities } from '@/hooks/useAbilities'
import { budgetPercent, formatMicros, worstBudget } from '@/lib/providerHub'
import type { ProviderHub } from '@/lib/providerHub'
import { decimalToMicros, microsToDecimal } from '@/lib/spendMoney'
import {
  useDeleteSpendBudget,
  usePutSpendBudget,
  useSpendBudgets,
  useSpendSummary,
  type SpendBudget,
  type SpendScope,
} from '@/queries/spendBudgets'
import { BUDGET_BAR } from './hubFormat'
import { SpendBudgetServers } from './SpendBudgetServers'
import { NamedTargetField } from '@/components/kit/NamedTargetField'
import { teamListQueryOptions } from '@/queries/teams'
import { userListQueryOptions } from '@/queries/users'

const WARN_DEFAULT = Number(import.meta.env.VITE_SPEND_WARN_PERCENT ?? 80)
const SCOPES: readonly SpendScope[] = ['instance', 'team', 'user']
const LABEL = 'text-xs font-medium text-muted-foreground'

interface Target {
  all: boolean
  scope: SpendScope
  scopeId: string
}

const scopeOf = (b: SpendBudget | undefined): SpendScope =>
  SCOPES.find((s) => s === b?.scopeType) ?? 'instance'

// The bar and counts come from the hub read, edits go to this provider's or the all-providers budget.
export function SpendBudgetCard({ hub }: { hub: ProviderHub }) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub.budgetCard' })
  const { can } = useAbilities()
  const budgets = useSpendBudgets()
  const put = usePutSpendBudget()
  const remove = useDeleteSpendBudget()
  const { t: tCommon } = useTranslation('common', {
    keyPrefix: 'spendBudgetDelete',
  })
  // Held apart from the form so a refetch cannot swap the budget being confirmed.
  const [doomed, setDoomed] = useState<SpendBudget | null>(null)
  const uid = useId()
  const summary = useSpendSummary().data ?? []
  const rows = (budgets.data ?? []).filter(
    (b) => b.provider === hub.provider.id || b.provider === '',
  )
  const rowOf = (id: string | undefined) => rows.find((b) => b.id === id)
  // A warn budget, or one that does not count this caller, never refuses a create.
  const blocking = hub.spend.budgets.filter(
    (b) =>
      b.state === 'blocked' &&
      rowOf(b.id)?.enforcement !== 'warn' &&
      summary.find((r) => r.budgetId === b.id)?.applies !== false,
  )
  const worst = worstBudget(blocking.length > 0 ? blocking : hub.spend.budgets)
  const shown = rowOf(worst?.id)
  const shownCurrency = shown?.currency || hub.spend.currency
  const pct = worst ? budgetPercent(worst) : 0
  const state = worst?.state ?? 'ok'
  // Counted by the API over every server, the list here is only a page of them.
  const { countedServers, unknownOutcomeServers } = hub.spend
  const canEdit = can('root')

  const budgetName = (b: SpendBudget) =>
    [
      t(b.provider === '' ? 'targets.all' : 'targets.provider'),
      t(`scopes.${scopeOf(b)}`),
      b.scopeId,
    ]
      .filter(Boolean)
      .join(', ')

  // The target follows the budgets until the form is touched, so a refetch never moves an edit.
  const [picked, setPicked] = useState<Target | null>(null)
  const [amountDraft, setAmount] = useState<string | null>(null)
  const [currencyDraft, setCurrency] = useState<string | null>(null)
  const [enforcementDraft, setEnforcement] = useState<string | null>(null)
  const ownRows = rows.filter((b) => b.provider === hub.provider.id)
  const first =
    (blocking.length > 0 ? shown : undefined) ??
    ownRows.find((b) => b.scopeType === 'instance') ??
    ownRows[0] ??
    shown
  const target = picked ?? {
    all: first?.provider === '',
    scope: scopeOf(first),
    scopeId: first?.scopeId ?? '',
  }
  const { all, scope, scopeId } = target
  const teams = useQuery({
    ...teamListQueryOptions(),
    retry: false,
    enabled: scope === 'team',
  }).data
  const users = useQuery({
    ...userListQueryOptions(),
    retry: false,
    enabled: scope === 'user',
  }).data
  const targets =
    scope === 'team' && Array.isArray(teams)
      ? teams.map((x) => ({ value: x.id, label: x.name }))
      : scope === 'user' && Array.isArray(users)
        ? users.map((x) => ({ value: x.id, label: x.display_name || x.email }))
        : null
  const provider = all ? '' : hub.provider.id
  const targetId = scope === 'instance' ? '' : scopeId.trim()
  // The store versions each scope, scope id and provider row on its own.
  const own = rows.find(
    (b) =>
      b.provider === provider &&
      b.scopeType === scope &&
      b.scopeId === targetId,
  )
  const amount = amountDraft ?? (own ? microsToDecimal(own.amountMicros) : '')
  const currency =
    currencyDraft ?? (own?.currency || hub.spend.currency || 'USD')
  const enforcement =
    enforcementDraft ?? (own?.enforcement === 'warn' ? 'warn' : 'lock')
  const parsed = decimalToMicros(amount)
  const amountBad = amount !== '' && (parsed === null || parsed <= 0)
  const currencyBad = !/^[A-Z]{3}$/.test(currency)
  const idBad = scope !== 'instance' && scopeId.trim() === ''
  const invalid = amount === '' || amountBad || currencyBad || idBad
  // Without the rows, version 0 would overwrite an existing budget unchecked.
  const unloaded = budgets.data === undefined

  const pin = () => {
    if (!unloaded) setPicked(target)
  }
  const retarget = (nextAll: boolean, nextScope: SpendScope) => {
    const match = (b: SpendBudget) =>
      b.provider === (nextAll ? '' : hub.provider.id) &&
      b.scopeType === nextScope
    const row = first && match(first) ? first : rows.find(match)
    setPicked({ all: nextAll, scope: nextScope, scopeId: row?.scopeId ?? '' })
    setAmount(null)
    setCurrency(null)
    setEnforcement(null)
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (invalid || unloaded) return
    pin()
    remove.reset()
    put.mutate({
      scopeType: scope,
      scopeId: targetId,
      provider,
      amount,
      currency,
      enforcement,
      warnPercent: own?.warnPercent || WARN_DEFAULT,
      maxPricePerServer: own?.maxPricePerServer ?? '',
      note: own?.note ?? '',
      version: own?.version ?? 0,
    })
  }

  const askDelete = (b: SpendBudget) => {
    remove.reset()
    setDoomed(b)
  }
  const confirmDelete = () => {
    if (!doomed) return
    setPicked(target)
    remove.mutate(doomed.id, {
      onSuccess: () => {
        put.reset()
        setAmount(null)
        setCurrency(null)
        setEnforcement(null)
        setDoomed(null)
      },
    })
  }

  return (
    <section
      aria-label={t('label')}
      className="space-y-3 rounded-xl border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h2 className="text-sm font-medium">{t('title')}</h2>
        <Badge
          variant={
            state === 'blocked'
              ? 'destructive'
              : state === 'warning'
                ? 'warning'
                : 'muted'
          }
        >
          {worst ? t(`state.${state}`) : t('state.none')}
        </Badge>
        <p className="text-xs text-muted-foreground">
          {t('counted', { count: countedServers })}
          {unknownOutcomeServers > 0
            ? ` ${t('unknown', { count: unknownOutcomeServers })}`
            : ''}
        </p>
      </div>
      {worst ? (
        <div className="space-y-1">
          <Progress
            value={pct}
            aria-label={t('bar', { used: pct })}
            className={BUDGET_BAR[state]}
          />
          <p className="text-xs tabular-nums text-muted-foreground">
            {t('usage', {
              used: formatMicros(worst.usedMicros, shownCurrency),
              limit: formatMicros(worst.limitMicros, shownCurrency),
              warn: worst.warnPercent,
            })}
          </p>
        </div>
      ) : (
        <p className="text-xs text-muted-foreground">{t('none')}</p>
      )}
      <SpendBudgetServers row={summary.find((r) => r.budgetId === shown?.id)} />
      {blocking.length > 0 ? (
        <p role="status" className="text-xs text-tone-danger">
          {t('blocking', {
            budgets: blocking
              .map((b) => {
                const row = rowOf(b.id)
                return row ? budgetName(row) : b.scope
              })
              .join('; '),
          })}
        </p>
      ) : shown ? (
        <p className="text-xs text-muted-foreground">
          {t('shown', { budget: budgetName(shown) })}
        </p>
      ) : null}
      {budgets.isError && unloaded ? (
        <LoadError
          error={budgets.error}
          onRetry={() => void budgets.refetch()}
        />
      ) : null}
      <form
        onSubmit={submit}
        className="flex flex-wrap items-end gap-2"
        aria-label={t('edit')}
      >
        <div className="grid gap-1">
          <label htmlFor={`${uid}-target`} className={LABEL}>
            {t('appliesTo')}
          </label>
          <NativeSelect
            id={`${uid}-target`}
            value={all ? 'all' : 'provider'}
            disabled={!canEdit}
            onChange={(e) => {
              retarget(e.target.value === 'all', scope)
            }}
          >
            <option value="provider">{t('targets.provider')}</option>
            <option value="all">{t('targets.all')}</option>
          </NativeSelect>
        </div>
        <div className="grid gap-1">
          <label htmlFor={`${uid}-scope`} className={LABEL}>
            {t('scope')}
          </label>
          <NativeSelect
            id={`${uid}-scope`}
            value={scope}
            disabled={!canEdit}
            onChange={(e) => {
              retarget(
                all,
                SCOPES.find((s) => s === e.target.value) ?? 'instance',
              )
            }}
          >
            {SCOPES.map((s) => (
              <option key={s} value={s}>
                {t(`scopes.${s}`)}
              </option>
            ))}
          </NativeSelect>
        </div>
        {scope !== 'instance' ? (
          <div className="grid gap-1">
            <label htmlFor={`${uid}-id`} className={LABEL}>
              {t('scopeId')}
            </label>
            <NamedTargetField
              id={`${uid}-id`}
              options={targets}
              value={scopeId}
              disabled={!canEdit}
              aria-invalid={idBad}
              className="w-40"
              placeholder={t(scope === 'team' ? 'pickTeam' : 'pickUser')}
              onChange={(next) => {
                setPicked({ ...target, scopeId: next })
                // Another target has its own stored limit to load.
                if (targets?.length) {
                  setAmount(null)
                  setCurrency(null)
                  setEnforcement(null)
                }
              }}
            />
          </div>
        ) : null}
        <div className="grid gap-1">
          <label htmlFor={`${uid}-amount`} className={LABEL}>
            {t('limit')}
          </label>
          <Input
            id={`${uid}-amount`}
            inputMode="decimal"
            value={amount}
            disabled={!canEdit}
            aria-invalid={amountBad}
            className="w-28 tabular-nums"
            onChange={(e) => {
              pin()
              setAmount(e.target.value)
            }}
          />
        </div>
        <div className="grid gap-1">
          <label htmlFor={`${uid}-cur`} className={LABEL}>
            {t('currency')}
          </label>
          <Input
            id={`${uid}-cur`}
            value={currency}
            maxLength={3}
            disabled={!canEdit}
            aria-invalid={currencyBad}
            className="w-20 uppercase"
            onChange={(e) => {
              pin()
              setCurrency(e.target.value.toUpperCase())
            }}
          />
        </div>
        <div className="grid gap-1">
          <label htmlFor={`${uid}-enf`} className={LABEL}>
            {t('enforcement')}
          </label>
          <NativeSelect
            id={`${uid}-enf`}
            value={enforcement}
            disabled={!canEdit}
            onChange={(e) => {
              pin()
              setEnforcement(e.target.value)
            }}
          >
            <option value="lock">{t('enforcements.lock')}</option>
            <option value="warn">{t('enforcements.warn')}</option>
          </NativeSelect>
        </div>
        <Button
          type="submit"
          size="sm"
          disabled={!canEdit || unloaded || invalid || put.isPending}
        >
          {put.isPending ? t('saving') : t('save')}
        </Button>
        {canEdit && own?.id ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={put.isPending || remove.isPending}
            onClick={() => {
              askDelete(own)
            }}
          >
            {tCommon('action')}
          </Button>
        ) : null}
        {!canEdit ? (
          <p className="text-xs text-muted-foreground">{t('viewerReason')}</p>
        ) : amountBad || currencyBad || idBad ? (
          <p role="alert" className="text-xs text-tone-danger">
            {amountBad ? t('errors.amount') : null}
            {currencyBad ? t('errors.currency') : null}
            {idBad ? t('errors.scopeId') : null}
          </p>
        ) : null}
      </form>
      {put.isError ? (
        <Alert variant="destructive">{put.error.message}</Alert>
      ) : null}
      {put.isSuccess ? (
        <p role="status" className="text-xs text-tone-success">
          {t('saved')}
        </p>
      ) : null}
      {remove.isSuccess ? (
        <p role="status" className="text-xs text-tone-success">
          {tCommon('done')}
        </p>
      ) : null}
      <ConfirmDialog
        open={doomed !== null}
        onOpenChange={(open) => {
          if (!open) setDoomed(null)
        }}
        tone="destructive"
        title={tCommon('title')}
        description={
          doomed
            ? tCommon('description', {
                budget: budgetName(doomed),
                amount: formatMicros(doomed.amountMicros, doomed.currency),
              })
            : undefined
        }
        confirmLabel={tCommon('confirm')}
        pendingLabel={tCommon('pending')}
        pending={remove.isPending}
        error={remove.isError ? remove.error.message : null}
        onConfirm={confirmDelete}
      />
    </section>
  )
}

// ref: f44c706cfc07
