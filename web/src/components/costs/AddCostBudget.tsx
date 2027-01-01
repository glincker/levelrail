import { NativeSelect } from '@/components/ui/native-select'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { useAppListOptional } from '../../queries/apps'
import { useCreateCostBudget } from '../../queries/costExplorer'
import { useProjectListOptional } from '../../queries/projects'
import type {
  CostBudgetAction,
  CostBudgetScope,
} from '../../types/costExplorer'

const SCOPES: CostBudgetScope[] = ['project', 'tag', 'app']
const ACTIONS: CostBudgetAction[] = ['none', 'throttle', 'pause']
const DEFAULT_THRESHOLDS = '50, 80, 100'
function parseThresholds(raw: string): number[] | null {
  const parts = raw.split(',').map((p) => p.trim())
  if (parts.some((part) => !/^\d+$/.test(part))) return null
  const nums = parts.map(Number)
  if (
    nums.length === 0 ||
    nums.some((n) => !Number.isSafeInteger(n) || n < 1)
  ) {
    return null
  }
  return nums
}

// Form for a named budget scoped to a project, tag or app.
export function AddCostBudget() {
  const { t } = useTranslation('costs')
  const create = useCreateCostBudget()
  const [name, setName] = useState('')
  const [scope, setScope] = useState<CostBudgetScope>('project')
  const projectQuery = useProjectListOptional()
  const appQuery = useAppListOptional(scope === 'app')
  const targets = scope === 'project' ? projectQuery : appQuery
  const projects = projectQuery.data ?? []
  const apps = appQuery.data ?? []
  const [value, setValue] = useState('')
  const [monthly, setMonthly] = useState('')
  const [thresholds, setThresholds] = useState(DEFAULT_THRESHOLDS)
  const [action, setAction] = useState<CostBudgetAction>('none')
  const ids = {
    name: useId(),
    scope: useId(),
    value: useId(),
    monthly: useId(),
    thresholds: useId(),
    action: useId(),
  }
  const amount = Number(monthly)
  const levels = parseThresholds(thresholds)
  const targetAvailable =
    scope === 'tag'
      ? value.trim() !== ''
      : scope === 'project'
        ? projects.some((project) => project.id === value)
        : apps.some((app) => app.name === value)
  const targetError = scope !== 'tag' && targets.isError
  const amountValid = Number.isFinite(amount) && amount > 0
  const valid =
    name.trim() !== '' &&
    targetAvailable &&
    !targetError &&
    amountValid &&
    levels !== null

  function submit() {
    if (!levels || create.isPending) return
    create.mutate(
      {
        name: name.trim(),
        scope,
        scope_value: value.trim(),
        monthly: amount,
        thresholds: levels,
        action,
      },
      {
        onSuccess: () => {
          toast.add({ type: 'success', title: t('budgets.created') })
          setName('')
          setValue('')
          setMonthly('')
          setThresholds(DEFAULT_THRESHOLDS)
          setAction('none')
        },
      },
    )
  }

  return (
    <form
      className="space-y-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (valid) submit()
      }}
    >
      <fieldset className="min-w-0 space-y-3" disabled={create.isPending}>
        <h3 className="text-sm font-medium">{t('budgets.addTitle')}</h3>
        <div className="grid gap-3 sm:grid-cols-3">
          <div className="space-y-1">
            <Label htmlFor={ids.name}>{t('budgets.name')}</Label>
            <Input
              id={ids.name}
              value={name}
              maxLength={80}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor={ids.scope}>{t('budgets.scope')}</Label>
            <NativeSelect
              id={ids.scope}
              value={scope}
              onChange={(e) => {
                setScope(e.target.value as CostBudgetScope)
                setValue('')
              }}
              className="w-full"
            >
              {SCOPES.map((s) => (
                <option key={s} value={s}>
                  {t(`budgets.scopes.${s}`)}
                </option>
              ))}
            </NativeSelect>
          </div>
          <div className="space-y-1">
            <Label htmlFor={ids.value}>{t(`budgets.target.${scope}`)}</Label>
            {scope === 'tag' ? (
              <Input
                id={ids.value}
                value={value}
                onChange={(e) => setValue(e.target.value)}
              />
            ) : (
              <>
                <NativeSelect
                  id={ids.value}
                  value={targetAvailable ? value : ''}
                  onChange={(e) => setValue(e.target.value)}
                  className="w-full min-w-0"
                  disabled={
                    targets.isPending ||
                    targets.isError ||
                    !targets.data?.length
                  }
                >
                  <option value="">
                    {targets.isPending
                      ? t('feedback.loading')
                      : targets.isError
                        ? t('feedback.targetsError')
                        : !targets.data?.length
                          ? t('feedback.noTargets')
                          : t(`budgets.target.${scope}`)}
                  </option>
                  {scope === 'project'
                    ? projects.map((p) => (
                        <option key={p.id} value={p.id}>
                          {p.name}
                        </option>
                      ))
                    : apps.map((a) => (
                        <option key={a.name} value={a.name}>
                          {a.name}
                        </option>
                      ))}
                </NativeSelect>
                {targetError ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => void targets.refetch()}
                    loading={targets.isFetching}
                  >
                    {t('feedback.retry')}
                  </Button>
                ) : null}
              </>
            )}
          </div>
        </div>
        <div className="grid gap-3 sm:grid-cols-3">
          <div className="space-y-1">
            <Label htmlFor={ids.monthly}>{t('budgets.monthly')}</Label>
            <Input
              id={ids.monthly}
              type="number"
              inputMode="decimal"
              min="0"
              step="any"
              aria-invalid={monthly !== '' && !amountValid}
              aria-describedby={
                monthly !== '' && !amountValid
                  ? `${ids.monthly}-error`
                  : undefined
              }
              value={monthly}
              onChange={(e) => setMonthly(e.target.value)}
            />
            {monthly !== '' && !amountValid ? (
              <p
                id={`${ids.monthly}-error`}
                className="text-xs text-destructive"
              >
                {t('feedback.amountError')}
              </p>
            ) : null}
          </div>
          <div className="space-y-1">
            <Label htmlFor={ids.thresholds}>{t('budgets.thresholds')}</Label>
            <Input
              id={ids.thresholds}
              value={thresholds}
              aria-invalid={levels === null}
              aria-describedby={
                levels === null ? `${ids.thresholds}-error` : undefined
              }
              onChange={(e) => setThresholds(e.target.value)}
            />
            {levels === null ? (
              <p
                id={`${ids.thresholds}-error`}
                className="text-xs text-destructive"
              >
                {t('feedback.thresholdsError')}
              </p>
            ) : null}
          </div>
          <div className="space-y-1">
            <Label htmlFor={ids.action}>{t('budgets.action')}</Label>
            <NativeSelect
              id={ids.action}
              value={action}
              onChange={(e) => setAction(e.target.value as CostBudgetAction)}
              className="w-full"
            >
              {ACTIONS.map((a) => (
                <option key={a} value={a}>
                  {t(`budgets.actions.${a}`)}
                </option>
              ))}
            </NativeSelect>
          </div>
        </div>
        <p className="text-xs text-muted-foreground">
          {t('budgets.actionHint')}
        </p>
      </fieldset>
      {create.isError ? (
        <p className="text-sm text-destructive" role="alert">
          {t('budgets.error', { message: create.error.message })}
        </p>
      ) : null}
      <Button
        type="submit"
        size="sm"
        loading={create.isPending}
        disabled={!valid || create.isPending}
      >
        {t('budgets.create')}
      </Button>
    </form>
  )
}
