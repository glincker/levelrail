import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useForm, useWatch } from 'react-hook-form'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import i18n from 'i18next'
import { RefreshCwGlassIcon } from '@thesvg/ui-react'
import type { AppDetail } from '../types/appDetail'
import { useQuery } from '@tanstack/react-query'
import { useUpdateApp } from '../queries/apps'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import { autoscaleQueryOptions } from '../queries/autoscale'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { SaveEffect } from './SaveEffect'
import { ConnectionBudgetWarning } from './ConnectionBudgetWarning'

// All three of internal/spec's StrategyRolling/StrategyRecreate/
// StrategyBlueGreen values are real, reconciler-backed choices
// (internal/reconcile/application's controller runs all three).
const SELECTABLE_STRATEGIES = ['recreate', 'blue-green', 'rolling'] as const

const deployStrategySchema = z.object({
  strategy: z.enum(['recreate', 'blue-green', 'rolling']),
  replicas: z.coerce
    .number({ error: () => i18n.t('deploys:strategyEditor.replicasRequired') })
    .int({ error: () => i18n.t('deploys:strategyEditor.replicasWhole') })
    .positive({ error: () => i18n.t('deploys:strategyEditor.replicasMin') }),
})

type DeployStrategyFormInput = z.input<typeof deployStrategySchema>
type DeployStrategyFormOutput = z.output<typeof deployStrategySchema>

function toFieldValues(app: AppDetail): DeployStrategyFormInput {
  return {
    strategy: app.strategy,
    replicas: app.replicas,
  }
}

const STRATEGY_LABEL_KEYS = {
  recreate: 'strategyEditor.recreate',
  'blue-green': 'strategyEditor.blueGreen',
  rolling: 'strategyEditor.rolling',
} as const

// Same full-replace-PUT pattern as DomainEditor/EnvEditor/
// ResourceLimitsEditor/HealthCheckEditor, bound to AppDetail.strategy/
// AppDetail.replicas. `values` + `resetOptions.keepDirtyValues`
// preserved for the same reason: this editor sits on the same AppDetail
// prop as the others and must not let a background refetch stomp
// unsaved edits in a sibling editor.
export function DeployStrategyEditor({ app }: { app: AppDetail }) {
  const { t } = useTranslation('common')
  const { t: td } = useTranslation('deploys')
  const updateApp = useUpdateApp(app.name, { inlineError: true })
  // A policy owns the replica count; the API refuses manual edits then.
  const autoscale = useQuery(autoscaleQueryOptions(app.name))
  const autoscaleOwnsReplicas = autoscale.isSuccess && autoscale.data != null
  const { control, register, handleSubmit, formState, reset } = useForm<
    DeployStrategyFormInput,
    unknown,
    DeployStrategyFormOutput
  >({
    resolver: zodResolver(deployStrategySchema),
    values: toFieldValues(app),
    resetOptions: { keepDirtyValues: true },
  })
  const unsavedGuard = useUnsavedGuard(formState.isDirty)
  const typedReplicas = Number(useWatch({ control, name: 'replicas' }))

  const onSubmit = handleSubmit((values) => {
    updateApp.mutate(
      { name: app.name, strategy: values.strategy, replicas: values.replicas },
      {
        onSuccess: () => {
          reset(values)
          toast.add({ title: td('strategyEditor.saved'), type: 'success' })
        },
      },
    )
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <RefreshCwGlassIcon className="size-5" />
          {td('strategyEditor.title')}
        </CardTitle>
        <CardDescription>{td('strategyEditor.intro')}</CardDescription>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4"
        >
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <Field data-invalid={formState.errors.strategy ? true : undefined}>
              <FieldLabel htmlFor="deploy-strategy">
                {td('strategyEditor.strategy')}
              </FieldLabel>
              <Controller
                control={control}
                name="strategy"
                render={({ field }) => (
                  <Select
                    value={field.value}
                    onValueChange={field.onChange}
                    aria-invalid={!!formState.errors.strategy}
                  >
                    <SelectTrigger id="deploy-strategy" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {SELECTABLE_STRATEGIES.map((value) => (
                        <SelectItem key={value} value={value}>
                          {td(STRATEGY_LABEL_KEYS[value])}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              />
              <FieldError errors={[formState.errors.strategy]} />
            </Field>

            <Field data-invalid={formState.errors.replicas ? true : undefined}>
              <FieldLabel htmlFor="deploy-replicas">
                {td('strategyEditor.replicas')}
              </FieldLabel>
              <Input
                id="deploy-replicas"
                type="number"
                step="1"
                min="1"
                {...register('replicas')}
                readOnly={autoscaleOwnsReplicas}
                aria-invalid={!!formState.errors.replicas}
              />
              <FieldError errors={[formState.errors.replicas]} />
              {autoscaleOwnsReplicas ? (
                <p className="text-xs text-muted-foreground">
                  {t('replicaNotice.autoscaleOwned')}
                </p>
              ) : null}
            </Field>
          </div>

          {autoscaleOwnsReplicas ? null : (
            <ConnectionBudgetWarning
              appName={app.name}
              current={app.replicas}
              replicas={typedReplicas}
            />
          )}

          {app.replicas > 1 ? (
            <p className="text-sm text-muted-foreground">
              {t('replicaNotice.sameServer', { replicas: app.replicas })}
            </p>
          ) : null}
          {app.strategy_reason ? (
            <p className="text-sm text-muted-foreground">
              {t('templateDefaults.strategyReason', {
                reason: app.strategy_reason,
              })}
            </p>
          ) : null}
          {app.strategy === 'recreate' ? (
            <p className="text-sm text-muted-foreground">
              {t('templateDefaults.recreateDowntime')}
            </p>
          ) : null}

          <SaveEffect
            setting="appStrategy"
            dirty={Boolean(formState.dirtyFields.strategy)}
          />
          <SaveEffect
            setting="appReplicas"
            dirty={Boolean(formState.dirtyFields.replicas)}
          />
          <div className="flex items-center gap-2">
            <Button type="submit" size="sm" disabled={updateApp.isPending}>
              {updateApp.isPending
                ? td('strategyEditor.saving')
                : td('strategyEditor.save')}
            </Button>
          </div>
          {updateApp.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{updateApp.error.message}</AlertDescription>
            </Alert>
          ) : null}
        </form>
      </CardContent>
      {unsavedGuard}
    </Card>
  )
}
