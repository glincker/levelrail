import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../queries/runtimeSettings'

export const IMAGE_SBOM_SETTING = 'supply_chain.image_sbom_enabled'
export const RESCAN_HOURS_SETTING = 'supply_chain.rescan_hours'
export const RESCAN_MAX_SETTING = 'supply_chain.rescan_max_per_pass'

function envInt(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isInteger(n) && n >= 0 ? n : fallback
}

// Mirror the registry ranges; env lets a deployment widen them without a rebuild.
const RESCAN_HOURS_MAX = envInt(import.meta.env.VITE_RESCAN_HOURS_MAX, 720)
const RESCAN_PASS_MAX = envInt(import.meta.env.VITE_RESCAN_PASS_MAX, 50)

function inRange(text: string, min: number, max: number): boolean {
  const n = Number(text)
  return text.trim() !== '' && Number.isInteger(n) && n >= min && n <= max
}

// SupplyChainRuntimeSettings edits the platform-wide image SBOM switch and the
// scheduled rescan. It renders nothing when the settings cannot be read.
export function SupplyChainRuntimeSettings() {
  const { t } = useTranslation('security')
  const { data } = useRuntimeSettings([
    IMAGE_SBOM_SETTING,
    RESCAN_HOURS_SETTING,
    RESCAN_MAX_SETTING,
  ])
  const save = useSetRuntimeSetting()
  const [hours, setHours] = useState<string | null>(null)
  const [perPass, setPerPass] = useState<string | null>(null)
  const find = (key: string) => data?.settings.find((s) => s.key === key)
  const sbom = find(IMAGE_SBOM_SETTING)
  const rescanHours = find(RESCAN_HOURS_SETTING)
  const rescanMax = find(RESCAN_MAX_SETTING)
  if (!sbom && !rescanHours && !rescanMax) return null

  const hoursText = hours ?? String(rescanHours?.value ?? '')
  const perPassText = perPass ?? String(rescanMax?.value ?? '')
  const hoursOk = inRange(hoursText, 0, RESCAN_HOURS_MAX)
  const perPassOk = inRange(perPassText, 1, RESCAN_PASS_MAX)
  const dirty =
    (rescanHours !== undefined && hoursText !== String(rescanHours.value)) ||
    (rescanMax !== undefined && perPassText !== String(rescanMax.value))

  function write(key: string, value: boolean | string, onDone?: () => void) {
    save.mutate(
      { key, value },
      {
        onSuccess: () => {
          onDone?.()
          toast.add({ title: t('supplyRuntime.saved'), type: 'success' })
        },
        onError: (error) => {
          toast.add({
            title: t('supplyRuntime.error'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  function saveRescan() {
    if (rescanHours && hoursText !== String(rescanHours.value)) {
      write(rescanHours.key, hoursText.trim(), () => {
        setHours(null)
      })
    }
    if (rescanMax && perPassText !== String(rescanMax.value)) {
      write(rescanMax.key, perPassText.trim(), () => {
        setPerPass(null)
      })
    }
  }

  return (
    <div className="space-y-3 rounded-md border border-border p-3">
      {sbom ? (
        <label className="flex items-start gap-2 text-sm">
          <input
            type="checkbox"
            className="mt-1 accent-primary"
            checked={sbom.value === true}
            disabled={save.isPending}
            onChange={(e) => {
              write(sbom.key, e.target.checked)
            }}
          />
          <span className="min-w-0">
            <span className="font-medium">{t('supplyRuntime.sbomLabel')}</span>
            <span className="block text-xs text-muted-foreground">
              {t('supplyRuntime.sbomHint')}
            </span>
          </span>
        </label>
      ) : null}
      {rescanHours || rescanMax ? (
        <form
          className="flex flex-wrap items-start gap-x-4 gap-y-2"
          onSubmit={(e) => {
            e.preventDefault()
            if (hoursOk && perPassOk && dirty) saveRescan()
          }}
        >
          {rescanHours ? (
            <div className="space-y-1">
              <label htmlFor="rescan-hours" className="text-sm font-medium">
                {t('supplyRuntime.hoursLabel')}
              </label>
              <Input
                id="rescan-hours"
                type="number"
                inputMode="numeric"
                min={0}
                max={RESCAN_HOURS_MAX}
                className="w-24"
                value={hoursText}
                aria-invalid={!hoursOk}
                aria-describedby="rescan-hours-hint"
                onChange={(e) => {
                  setHours(e.target.value)
                }}
              />
              <p
                id="rescan-hours-hint"
                className="max-w-64 text-xs text-muted-foreground"
              >
                {t('supplyRuntime.hoursHint', { max: RESCAN_HOURS_MAX })}
              </p>
            </div>
          ) : null}
          {rescanMax ? (
            <div className="space-y-1">
              <label htmlFor="rescan-per-pass" className="text-sm font-medium">
                {t('supplyRuntime.perPassLabel')}
              </label>
              <Input
                id="rescan-per-pass"
                type="number"
                inputMode="numeric"
                min={1}
                max={RESCAN_PASS_MAX}
                className="w-24"
                value={perPassText}
                aria-invalid={!perPassOk}
                aria-describedby="rescan-per-pass-hint"
                onChange={(e) => {
                  setPerPass(e.target.value)
                }}
              />
              <p
                id="rescan-per-pass-hint"
                className="max-w-64 text-xs text-muted-foreground"
              >
                {t('supplyRuntime.perPassHint', { max: RESCAN_PASS_MAX })}
              </p>
            </div>
          ) : null}
          <Button
            type="submit"
            size="sm"
            className="mt-6"
            disabled={!hoursOk || !perPassOk || !dirty || save.isPending}
          >
            {t('supplyRuntime.save')}
          </Button>
        </form>
      ) : null}
    </div>
  )
}
