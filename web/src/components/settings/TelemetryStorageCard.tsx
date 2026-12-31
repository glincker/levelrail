import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { FillBar, InfoTip } from '@/components/kit'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '@/hooks/useIsRoot'
import { formatBytes } from '@/lib/format'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../../queries/runtimeSettings'
import {
  telemetryStorageKey,
  usePreviewTelemetryStorage,
  useReclaimTelemetryStorage,
  useTelemetryStorage,
  type TelemetrySourceId,
  type TelemetryStorage,
} from '../../queries/telemetryStorage'
import type { RuntimeSettingWrite } from '../../types/runtimeSettings'

const BUDGET_KEY = 'telemetry.disk_budget_mb'
const ENFORCE_KEY = 'telemetry.disk_budget_enforce'

function useSourceLabel() {
  const { t } = useTranslation('storageParts')
  return (id: TelemetrySourceId) => {
    switch (id) {
      case 'metrics':
        return t('telemetry.sources.metrics')
      case 'logs':
        return t('telemetry.sources.logs')
      case 'traces':
        return t('telemetry.sources.traces')
      case 'errors':
        return t('telemetry.sources.errors')
      case 'requests':
        return t('telemetry.sources.requests')
      case 'deploy_logs':
        return t('telemetry.sources.deployLogs')
      default:
        return t('telemetry.sources.other')
    }
  }
}

// One total budget for metrics, logs, traces, errors and request data.
export function TelemetryStorageCard() {
  const { t } = useTranslation('storageParts')
  const storage = useTelemetryStorage()
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          {t('telemetry.title')}
          <InfoTip compact>
            <p>{t('telemetry.description')}</p>
            <p className="mt-2 font-mono">{t('telemetry.cli')}</p>
          </InfoTip>
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {storage.data ? (
          <Usage data={storage.data} />
        ) : (
          <p className="text-sm text-muted-foreground" role="status">
            {storage.error ? storage.error.message : t('telemetry.loading')}
          </p>
        )}
      </CardContent>
    </Card>
  )
}

function Usage({ data }: { data: TelemetryStorage }) {
  const { t } = useTranslation('storageParts')
  const label = useSourceLabel()
  const isRoot = useIsRoot()
  const preview = usePreviewTelemetryStorage()
  const reclaim = useReclaimTelemetryStorage()
  const used = formatBytes(data.live_bytes)
  const budget = formatBytes(data.budget_bytes)
  return (
    <>
      <p className="text-sm font-medium tabular-nums">
        {data.budget_bytes > 0
          ? t('telemetry.used', { used, budget })
          : t('telemetry.usedNoBudget', { used })}
      </p>
      {data.budget_bytes > 0 ? (
        <FillBar
          value={(data.live_bytes / data.budget_bytes) * 100}
          label={t('telemetry.title')}
          tone={data.over_budget ? 'warning' : 'accent'}
        />
      ) : null}
      {data.over_budget ? (
        <p className="text-sm text-tone-warning" role="status">
          {data.enforce ? t('telemetry.overTrimming') : t('telemetry.overWarn')}
        </p>
      ) : data.days_until_full != null ? (
        <p className="text-sm text-muted-foreground">
          {t('telemetry.fullIn', {
            count: Math.round(data.days_until_full),
          })}
        </p>
      ) : null}
      <ul className="space-y-1">
        {data.sources.map((s) => (
          <li
            key={s.source}
            className="flex flex-wrap items-center justify-between gap-2 text-sm"
          >
            <span className="min-w-0">{label(s.source)}</span>
            <span className="text-sm text-muted-foreground tabular-nums">
              {formatBytes(s.bytes)}
              {s.growth_bytes_per_day > 0
                ? ` ${t('telemetry.perDay', { size: formatBytes(s.growth_bytes_per_day) })}`
                : ''}
            </span>
          </li>
        ))}
      </ul>
      <Link
        to="/settings/observability"
        className="inline-block rounded-sm text-sm underline underline-offset-4 focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none"
      >
        {t('telemetry.byApp')}
      </Link>
      {isRoot ? <Controls enforce={data.enforce} /> : null}
      <div className="flex flex-wrap gap-2">
        {isRoot ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={preview.isPending}
            onClick={() => preview.mutate(undefined)}
          >
            {t('telemetry.preview')}
          </Button>
        ) : null}
        {isRoot && data.enforce && data.over_budget ? (
          <Button
            type="button"
            size="sm"
            disabled={reclaim.isPending}
            onClick={() =>
              reclaim.mutate(undefined, {
                onSuccess: (r) =>
                  toast.add({
                    title: t('telemetry.trimmed', {
                      before: formatBytes(r.before_bytes),
                      after: formatBytes(r.after_bytes),
                    }),
                    type: 'success',
                  }),
                onError: (e) => toast.add({ title: e.message, type: 'error' }),
              })
            }
          >
            {t('telemetry.trimNow')}
          </Button>
        ) : null}
      </div>
      <div aria-live="polite" className="space-y-1 text-sm">
        {preview.error ? (
          <p className="text-destructive">{preview.error.message}</p>
        ) : null}
        {preview.data && preview.data.cuts.length === 0 ? (
          <p className="text-muted-foreground">{t('telemetry.nothing')}</p>
        ) : null}
        {preview.data?.cuts.map((c) => (
          <p key={c.source}>
            {t('telemetry.cut', {
              source: label(c.source),
              size: formatBytes(c.bytes),
              rows: c.rows,
            })}
            {c.apps.length > 0 ? (
              <span className="text-muted-foreground">
                {' '}
                {c.apps.join(', ')}
              </span>
            ) : null}
          </p>
        ))}
        {preview.data && preview.data.unmet_bytes > 0 ? (
          <p className="text-muted-foreground">
            {t('telemetry.unmet', {
              size: formatBytes(preview.data.unmet_bytes),
            })}
          </p>
        ) : null}
      </div>
    </>
  )
}

function Controls({ enforce }: { enforce: boolean }) {
  const { t } = useTranslation('storageParts')
  const qc = useQueryClient()
  const settings = useRuntimeSettings([BUDGET_KEY, ENFORCE_KEY])
  const save = useSetRuntimeSetting()
  const [draft, setDraft] = useState<string | null>(null)
  const [confirming, setConfirming] = useState(false)
  const saved = settings.data?.settings.find((s) => s.key === BUDGET_KEY)?.value
  const value = draft ?? (saved === undefined ? '' : String(saved))

  const write = (key: string, next: RuntimeSettingWrite) =>
    save.mutate(
      { key, value: next },
      {
        onSuccess: () => {
          setDraft(null)
          setConfirming(false)
          void qc.invalidateQueries({ queryKey: telemetryStorageKey })
        },
        onError: (e) => toast.add({ title: e.message, type: 'error' }),
      },
    )

  return (
    <div className="flex flex-wrap items-end gap-4">
      <form
        className="flex items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (/^-?\d+$/.test(value.trim())) write(BUDGET_KEY, value.trim())
        }}
      >
        <div className="space-y-1">
          <Label htmlFor="telemetry-budget">{t('telemetry.budgetLabel')}</Label>
          <Input
            id="telemetry-budget"
            type="number"
            min={-1}
            className="w-32"
            value={value}
            onChange={(e) => setDraft(e.target.value)}
          />
        </div>
        <Button type="submit" size="sm" disabled={save.isPending || !draft}>
          {t('telemetry.save')}
        </Button>
      </form>
      <label className="flex items-center gap-2 text-sm">
        <Switch
          aria-label={t('telemetry.enforce')}
          checked={enforce}
          disabled={save.isPending}
          onCheckedChange={(on: boolean) =>
            on ? setConfirming(true) : write(ENFORCE_KEY, false)
          }
        />
        {t('telemetry.enforce')}
      </label>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('telemetry.confirmTitle')}
        description={t('telemetry.confirmBody')}
        confirmLabel={t('telemetry.confirm')}
        tone="destructive"
        pending={save.isPending}
        onConfirm={() => write(ENFORCE_KEY, true)}
      />
    </div>
  )
}

// ref: f02e96720987
