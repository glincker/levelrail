import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Controller, type Control, type FieldErrors } from 'react-hook-form'
import { InfoTip } from '@/components/kit'
import { Input } from '@/components/ui/input'
import { Progress } from '@/components/ui/progress'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { useDebouncedValue } from '../hooks/useDebouncedValue'
import {
  sloConfigFromForm,
  useSloPreview,
  type SloPreview,
} from '../queries/sloPreview'
import type { SloConfig, SloObjective } from '../types/alerts'

export interface SloFormShape {
  sloObjective: SloObjective
  sloTarget: string | number
  sloLatencyMs: string | number
}

const PREVIEW_DEBOUNCE_MS = 400

function windowLabel(seconds: number): string {
  if (seconds % 86400 === 0) return `${seconds / 86400}d`
  if (seconds % 3600 === 0) return `${seconds / 3600}h`
  return `${Math.round(seconds / 60)}m`
}

function formatBurn(v: number): string {
  return `${v < 10 ? v.toFixed(2) : v.toFixed(1)}x`
}

function BudgetMeter({ preview }: { preview: SloPreview }) {
  const { t } = useTranslation('observability')
  const remaining = preview.budget_remaining * 100
  const shown = Math.max(0, Math.min(100, remaining))
  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between text-xs">
        <span className="flex items-center gap-1 font-medium text-foreground">
          {t('slo.budgetRemaining')}
          <InfoTip label={t('slo.aboutBudget')}>{t('slo.budgetTip')}</InfoTip>
        </span>
        <span
          className={
            remaining < 0
              ? 'font-mono text-destructive'
              : 'font-mono text-foreground'
          }
        >
          {remaining.toFixed(1)}%
        </span>
      </div>
      <Progress value={shown} aria-label={t('slo.budgetRemaining')} />
    </div>
  )
}

// Live "error budget remaining" and per-tier burn rates for the SLO being
// edited, from the same query an slo_burn rule evaluates.
export function SloPreviewPanel({
  app,
  config,
}: {
  app: string
  config: SloConfig
}) {
  const { t } = useTranslation('observability')
  const debounced = useDebouncedValue(config, PREVIEW_DEBOUNCE_MS)
  const { data, isLoading, isError } = useSloPreview(app, debounced)

  if (isLoading) {
    return (
      <p className="text-xs text-muted-foreground">{t('slo.loadingPreview')}</p>
    )
  }
  if (isError || data === null || data === undefined) {
    return (
      <p className="text-xs text-muted-foreground">
        {t('slo.previewUnavailable')}
      </p>
    )
  }
  if (!data.has_traffic) {
    return (
      <p className="text-xs text-muted-foreground">
        {t('slo.noRequestTraffic')}
      </p>
    )
  }
  return (
    <div
      className="space-y-3 rounded-lg border border-border bg-muted/30 p-3"
      data-testid="slo-preview"
    >
      <BudgetMeter preview={data} />
      <div>
        <p className="mb-1 flex items-center gap-1 text-xs font-medium text-foreground">
          {t('slo.currentBurn')}
          <InfoTip label={t('slo.aboutBurn')}>{t('slo.burnRateTip')}</InfoTip>
        </p>
        <ul className="space-y-1 text-xs">
          {data.tiers.map((tier) => (
            <li
              key={tier.name}
              className="flex items-center justify-between gap-2 text-muted-foreground"
            >
              <span>
                {t('slo.windowLine', {
                  severity: tier.page ? t('slo.page') : t('slo.ticket'),
                  factor: tier.factor,
                  long: windowLabel(tier.long_seconds),
                  short: windowLabel(tier.short_seconds),
                })}
              </span>
              <span
                className={
                  tier.firing
                    ? 'font-mono font-semibold text-destructive'
                    : 'font-mono text-foreground'
                }
              >
                {formatBurn(tier.long_burn)} / {formatBurn(tier.short_burn)}
              </span>
            </li>
          ))}
        </ul>
      </div>
    </div>
  )
}

interface SloRuleFieldsProps {
  idPrefix: string
  app: string
  control: Control<SloFormShape>
  errors: FieldErrors<SloFormShape>
  objective: SloObjective
  target: string | number
  latencyMs: string | number
}

export function SloRuleFields({
  idPrefix,
  app,
  control,
  errors,
  objective,
  target,
  latencyMs,
}: SloRuleFieldsProps) {
  const { t } = useTranslation('observability')
  const config = useMemo(
    () => sloConfigFromForm(objective, target, latencyMs),
    [objective, target, latencyMs],
  )
  return (
    <>
      <p className="text-sm text-muted-foreground">{t('slo.intro')}</p>
      <Field>
        <FieldLabel htmlFor={`${idPrefix}-slo-objective`}>
          {t('slo.objective')}
        </FieldLabel>
        <Controller
          control={control}
          name="sloObjective"
          render={({ field }) => (
            <Select value={field.value} onValueChange={field.onChange}>
              <SelectTrigger
                id={`${idPrefix}-slo-objective`}
                className="w-full"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="availability">
                  {t('slo.availability')}
                </SelectItem>
                <SelectItem value="latency">{t('slo.latency')}</SelectItem>
              </SelectContent>
            </Select>
          )}
        />
      </Field>
      <Field>
        <div className="flex items-center gap-1">
          <FieldLabel htmlFor={`${idPrefix}-slo-target`}>
            {t('slo.target')}
          </FieldLabel>
          <InfoTip label={t('slo.aboutBurn')}>{t('slo.burnRateTip')}</InfoTip>
        </div>
        <Controller
          control={control}
          name="sloTarget"
          render={({ field }) => (
            <Input
              id={`${idPrefix}-slo-target`}
              type="number"
              step="0.01"
              min="50"
              max="99.999"
              value={field.value}
              onChange={field.onChange}
              onBlur={field.onBlur}
            />
          )}
        />
        <FieldDescription>{t('slo.targetHint')}</FieldDescription>
        <FieldError errors={[errors.sloTarget]} />
      </Field>
      {objective === 'latency' ? (
        <Field>
          <FieldLabel htmlFor={`${idPrefix}-slo-latency`}>
            {t('slo.latencyLimit')}
          </FieldLabel>
          <Controller
            control={control}
            name="sloLatencyMs"
            render={({ field }) => (
              <Input
                id={`${idPrefix}-slo-latency`}
                type="number"
                step="1"
                min="5"
                value={field.value}
                onChange={field.onChange}
                onBlur={field.onBlur}
              />
            )}
          />
          <FieldDescription>{t('slo.latencyHint')}</FieldDescription>
          <FieldError errors={[errors.sloLatencyMs]} />
        </Field>
      ) : null}
      <SloPreviewPanel app={app} config={config} />
    </>
  )
}
