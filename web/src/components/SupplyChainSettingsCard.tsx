import { useState, lazy, Suspense } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { InfoTip, SkeletonLine } from './kit'
import {
  useOverrideScanGate,
  useSetSupplyChain,
  useSupplyChainSettings,
} from '../queries/supplyChain'
import { ScanFailurePolicy } from './ScanFailurePolicy'
import { SupplyChainRuntimeSettings } from './SupplyChainRuntimeSettings'
import { SupplyChainExceptionsPanel } from './SupplyChainExceptionsPanel'
import type { ScanGate, SupplyChainSettings } from '../types/supplyChain'
import { AppBaseImageCard } from './AppBaseImageCard'

const LanguageVersionCard = lazy(
  () => import('./languageVersions/LanguageVersionCard'),
)
import { SupplyChainProvenancePanel } from './SupplyChainProvenancePanel'

const GATES: ScanGate[] = ['off', 'warn', 'block_on_critical', 'block_on_high']

function GateSelector({
  value,
  disabled,
  onChange,
}: {
  value: ScanGate
  disabled: boolean
  onChange: (gate: ScanGate) => void
}) {
  const { t } = useTranslation('security')
  const options = GATES.map((gate) => {
    const key =
      gate === 'block_on_high'
        ? ('supplyGate.blockOnHigh' as const)
        : (`supplyCard.gates.${gate}` as const)
    return {
      gate,
      label: t(`${key}.label`),
      summary: t(`${key}.summary`),
      detail: t(`${key}.detail`),
    }
  })
  return (
    <div
      role="radiogroup"
      aria-label={t('supplyCard.gateLabel')}
      className="grid gap-2"
    >
      {options.map((g) => {
        const id = `scan-gate-${g.gate}`
        const selected = value === g.gate
        return (
          <div
            key={g.gate}
            className={cn(
              'flex items-start gap-2 rounded-md border p-3',
              selected
                ? 'border-state-selected-border bg-state-selected'
                : 'border-border',
              disabled && 'opacity-60',
            )}
          >
            <label
              htmlFor={id}
              className={cn(
                'grid min-w-0 flex-1 cursor-pointer grid-cols-[auto_1fr] items-start gap-x-3 text-sm font-medium text-foreground',
                disabled && 'cursor-not-allowed',
              )}
            >
              <input
                id={id}
                type="radio"
                name="scan-gate"
                className="mt-1 row-span-2 accent-primary"
                checked={selected}
                disabled={disabled}
                onChange={() => onChange(g.gate)}
              />
              {g.label}
              <span className="font-normal text-muted-foreground">
                {g.summary}
              </span>
            </label>
            <InfoTip label={t('supplyCard.aboutGate', { gate: g.label })}>
              {g.detail}
            </InfoTip>
          </div>
        )
      })}
    </div>
  )
}

// SupplyChainSettingsCard turns vulnerability scanning on per app and picks
// what a scan may do to a release (GET/PUT /api/v1/apps/{name}/supply-chain).
export function SupplyChainSettingsCard({ appName }: { appName: string }) {
  const settings = useSupplyChainSettings(appName)
  const { t } = useTranslation('security')
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <ShieldCheckGlassIcon className="size-5 text-muted-foreground" />
            {t('supplyCard.title')}
            <InfoTip label={t('supplyCard.aboutScanning')}>
              {t('supplyCard.aboutScanningBody')}
            </InfoTip>
          </CardTitle>
          <CardDescription>{t('supplyCard.description')}</CardDescription>
        </CardHeader>
        <CardContent>
          {settings.isPending ? (
            <div className="space-y-2" aria-label={t('supplyCard.loading')}>
              <SkeletonLine width="60%" />
              <SkeletonLine width="40%" />
            </div>
          ) : settings.isError ? (
            <p className="text-sm text-muted-foreground">
              {t('supplyCard.unavailable')}
            </p>
          ) : (
            <SupplyChainForm appName={appName} settings={settings.data} />
          )}
        </CardContent>
      </Card>
      <SupplyChainProvenancePanel appName={appName} />
      <AppBaseImageCard appName={appName} />
      <Suspense fallback={null}>
        <LanguageVersionCard appName={appName} />
      </Suspense>
    </div>
  )
}

function SupplyChainForm({
  appName,
  settings,
}: {
  appName: string
  settings: SupplyChainSettings
}) {
  const save = useSetSupplyChain(appName)
  const override = useOverrideScanGate(appName)
  const { t } = useTranslation('security')
  const [reason, setReason] = useState('')
  const blocked =
    settings.scan_gate === 'block_on_critical' ||
    settings.scan_gate === 'block_on_high'

  function onError(title: string) {
    return (error: Error) =>
      toast.add({ title, description: error.message, type: 'error' })
  }

  function toggle() {
    const next = !settings.scan_enabled
    save.mutate(
      next ? { scan_enabled: true } : { scan_enabled: false, scan_gate: 'off' },
      {
        onSuccess: () =>
          toast.add({
            title: next ? t('supplyCard.onToast') : t('supplyCard.offToast'),
            type: 'success',
          }),
        onError: onError(t('supplyCard.updateFailed')),
      },
    )
  }

  function changeGate(gate: ScanGate) {
    save.mutate(
      { scan_gate: gate },
      {
        onSuccess: () =>
          toast.add({ title: t('supplyCard.gateUpdated'), type: 'success' }),
        onError: onError(t('supplyCard.gateFailed')),
      },
    )
  }

  function arm() {
    override.mutate(reason.trim(), {
      onSuccess: () => {
        setReason('')
        toast.add({
          title: t('supplyCard.armed'),
          type: 'success',
        })
      },
      onError: onError(t('supplyCard.armFailed')),
    })
  }

  return (
    <div className="space-y-5">
      {!settings.server_enabled && (
        <p className="rounded-md border border-border bg-muted/50 p-3 text-sm text-muted-foreground">
          <Trans
            t={t}
            i18nKey="supplyCard.serverOff"
            components={{ code: <code className="font-mono text-xs" /> }}
          />
        </p>
      )}
      {!settings.build_attest && (
        <p className="rounded-md border border-border bg-muted/50 p-3 text-sm text-muted-foreground">
          <Trans
            t={t}
            i18nKey="supplyCard.noAttest"
            components={{ code: <code className="font-mono text-xs" /> }}
          />
        </p>
      )}

      <div className="flex flex-wrap items-start justify-between gap-3 rounded-md border border-border p-3">
        <div className="min-w-0 space-y-0.5">
          <p className="text-sm font-medium">
            {t('supplyCard.scanEach')}
            <span className="ml-1.5 align-middle">
              <InfoTip label={t('supplyCard.aboutCost')}>
                {t('supplyCard.costBody', {
                  scanner: settings.scanner,
                  image: settings.scanner_image,
                })}
              </InfoTip>
            </span>
          </p>
          <p className="text-sm text-muted-foreground">
            {t('supplyCard.uses', { scanner: settings.scanner })}
          </p>
        </div>
        <Button
          size="sm"
          variant={settings.scan_enabled ? 'outline' : 'default'}
          onClick={toggle}
          disabled={save.isPending || !settings.server_enabled}
          aria-pressed={settings.scan_enabled}
        >
          {settings.scan_enabled
            ? t('supplyCard.turnOff')
            : t('supplyCard.turnOn')}
        </Button>
      </div>

      {settings.scan_enabled && (
        <>
          <GateSelector
            value={settings.scan_gate}
            disabled={save.isPending}
            onChange={changeGate}
          />
          {blocked && <ScanFailurePolicy />}
          <SupplyChainRuntimeSettings />
          <SupplyChainExceptionsPanel appName={appName} />
          {blocked && (
            <div className="space-y-1.5">
              <Label
                htmlFor="scan-override"
                className="flex items-center gap-1.5"
              >
                {t('supplyCard.letThrough')}
                <InfoTip label={t('supplyCard.aboutOverride')}>
                  {t('supplyCard.overrideBody')}
                </InfoTip>
              </Label>
              {settings.override_armed ? (
                <p className="text-sm text-muted-foreground">
                  {t('supplyCard.armedReason', {
                    reason: settings.override_reason,
                  })}
                </p>
              ) : (
                <div className="flex flex-wrap gap-2">
                  <Input
                    id="scan-override"
                    className="min-w-0 flex-1"
                    value={reason}
                    onChange={(e) => setReason(e.target.value)}
                    placeholder={t('supplyCard.reasonPlaceholder')}
                  />
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={arm}
                    disabled={reason.trim() === '' || override.isPending}
                  >
                    {t('supplyCard.arm')}
                  </Button>
                </div>
              )}
            </div>
          )}
        </>
      )}
    </div>
  )
}
