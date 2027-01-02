import { useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FlagGlassIcon } from '@thesvg/ui-react'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { Switch } from '@/components/ui/switch'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { FeatureFlagDialog } from './FeatureFlagDialog'
import { DeleteFeatureFlagDialog } from './DeleteFeatureFlagDialog'
import { useFeatureFlags, useUpdateFeatureFlag } from '../queries/featureFlags'
import type { FeatureFlag } from '../types/featureFlags'
import { FeatureFlagSdkHelp } from './FeatureFlagSdkHelp'

function TargetingSummary({ flag }: { flag: FeatureFlag }) {
  const { t } = useTranslation('common')
  const parts = Object.entries(flag.environments ?? {})
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([name, on]) =>
      t(
        on
          ? 'featureFlagTargeting.summaryEnvOn'
          : 'featureFlagTargeting.summaryEnvOff',
        { name },
      ),
    )
  if (flag.rules?.length) {
    parts.push(
      t('featureFlagTargeting.summaryRules', { total: flag.rules.length }),
    )
  }
  if (parts.length === 0) return null
  return (
    <span className="block text-xs break-words text-muted-foreground">
      {parts.join(', ')}
    </span>
  )
}

// An environment value overrides the main switch, so say so where it looks off.
function StillOnIn({ flag }: { flag: FeatureFlag }) {
  const { t } = useTranslation('common')
  if (flag.enabled) return null
  const names = Object.entries(flag.environments ?? {})
    .filter(([, on]) => on)
    .map(([name]) => name)
    .sort((a, b) => a.localeCompare(b))
  if (names.length === 0) return null
  return (
    <span className="block text-xs font-medium break-words text-foreground">
      {t('featureFlagTargeting.stillOnIn', { names: names.join(', ') })}
    </span>
  )
}

// EnabledToggle flips a flag's Enabled kill switch in place through the
// same PUT .../flags/{id} the edit dialog uses, resubmitting its current
// Name/Description/RolloutPercentage unchanged: there is no separate
// PATCH-just-enabled route, matching EnabledToggle's own precedent in
// ScheduledTasksPanel. Every caller of GET /api/v1/flags/evaluate/{key}
// sees the new value on its very next call, no redeploy involved.
function EnabledToggle({
  appName,
  flag,
}: {
  appName: string
  flag: FeatureFlag
}) {
  const updateFlag = useUpdateFeatureFlag(appName)
  const { t } = useTranslation('common')

  return (
    <Switch
      checked={flag.enabled}
      disabled={updateFlag.isPending}
      aria-label={t(flag.enabled ? 'flagsUi.disable' : 'flagsUi.enable', {
        name: flag.name,
      })}
      onCheckedChange={(checked) => {
        updateFlag.mutate(
          {
            id: flag.id,
            req: {
              name: flag.name,
              description: flag.description ?? '',
              enabled: checked,
              rollout_percentage: flag.rollout_percentage,
            },
          },
          {
            onError: (error) => {
              toast.add({ title: error.message, type: 'error' })
            },
          },
        )
      }}
    />
  )
}

// RolloutInput edits rollout_percentage in place, committed on blur (not
// on every keystroke) so a caller mid-typing a two-digit number doesn't
// fire a request per digit. Same live-effect immediately shape as
// EnabledToggle above.
function RolloutInput({
  appName,
  flag,
}: {
  appName: string
  flag: FeatureFlag
}) {
  const updateFlag = useUpdateFeatureFlag(appName)
  const [value, setValue] = useState(String(flag.rollout_percentage))
  const { t } = useTranslation('common')
  const [empty, setEmpty] = useState(false)
  const errId = useId()

  function commit() {
    // An empty box is not 0%: saving it would switch the flag off for everyone.
    if (value.trim() === '') {
      setEmpty(true)
      return
    }
    const parsed = Math.min(100, Math.max(0, Number(value) || 0))
    setValue(String(parsed))
    if (parsed === flag.rollout_percentage) {
      return
    }
    updateFlag.mutate(
      {
        id: flag.id,
        req: {
          name: flag.name,
          description: flag.description ?? '',
          enabled: flag.enabled,
          rollout_percentage: parsed,
        },
      },
      {
        onError: (error) => {
          setValue(String(flag.rollout_percentage))
          toast.add({ title: error.message, type: 'error' })
        },
      },
    )
  }

  return (
    <div className="flex flex-wrap items-center gap-1">
      <Input
        type="number"
        min={0}
        max={100}
        step={1}
        className="h-8 w-16"
        value={value}
        disabled={updateFlag.isPending}
        aria-label={t('flagsUi.rolloutFor', { name: flag.name })}
        aria-invalid={empty || undefined}
        aria-describedby={empty ? errId : undefined}
        onChange={(e) => {
          setValue(e.target.value)
          setEmpty(false)
        }}
        onBlur={commit}
      />
      <span className="text-xs text-muted-foreground">%</span>
      {empty ? (
        <p id={errId} role="alert" className="text-xs text-destructive">
          {t('flagsUi.rolloutEmpty')}
        </p>
      ) : null}
    </div>
  )
}

export function FeatureFlagsPanel({ appName }: { appName: string }) {
  const { data, isLoading, error } = useFeatureFlags(appName)
  const flags = data ?? []
  const { t } = useTranslation('common')
  const columns = useMemo<ResponsiveColumn<FeatureFlag>[]>(
    () => [
      {
        id: 'key',
        header: t('flagsUi.key'),
        primary: true,
        cell: (f) => (
          <span className="font-mono text-xs break-all text-foreground">
            {f.key}
          </span>
        ),
      },
      {
        id: 'name',
        header: t('flagsUi.name'),
        priority: 2,
        cell: (f) => (
          <span className="text-foreground">
            {f.name}
            <TargetingSummary flag={f} />
          </span>
        ),
      },
      {
        id: 'enabled',
        header: t('flagsUi.enabled'),
        cell: (f) => (
          <div className="space-y-1">
            <EnabledToggle appName={appName} flag={f} />
            <StillOnIn flag={f} />
          </div>
        ),
      },
      {
        id: 'rollout',
        header: t('flagsUi.rollout'),
        cell: (f) => <RolloutInput appName={appName} flag={f} />,
      },
    ],
    [appName, t],
  )

  return (
    <section className="rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="flex items-center gap-1.5 text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
            <FlagGlassIcon
              className="size-5 text-muted-foreground"
              aria-hidden="true"
            />
            {t('flagsUi.title')}
          </h2>
          <p className="mt-1 text-xs text-muted-foreground">
            {t('flagsUi.intro')}
          </p>
        </div>
        <FeatureFlagDialog appName={appName} />
      </div>

      <FeatureFlagSdkHelp />

      <div className="mt-3">
        {isLoading ? (
          <TableSkeleton columnCount={5} rowCount={3} />
        ) : error ? (
          <p className="text-sm text-destructive">{error.message}</p>
        ) : flags.length === 0 ? (
          <EmptyState
            icon={<FlagGlassIcon className="size-6" />}
            title={t('flagsUi.empty')}
            description={t('flagsUi.emptyBody')}
            action={<FeatureFlagDialog appName={appName} />}
          />
        ) : (
          <ResponsiveTable
            rows={flags}
            columns={columns}
            getRowId={(f) => f.id}
            ariaLabel={t('tableLabels.featureFlags')}
            renderActions={(f) => (
              <span className="flex flex-wrap justify-end gap-2">
                <FeatureFlagDialog appName={appName} flag={f} />
                <DeleteFeatureFlagDialog appName={appName} flag={f} />
              </span>
            )}
          />
        )}
      </div>
    </section>
  )
}
