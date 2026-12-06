import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  ResetConfirmationError,
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../queries/runtimeSettings'

export const SCAN_FAILURE_SETTING = 'supply_chain.gate_on_scan_failure'
const CHOICES = ['open', 'closed'] as const
type Choice = (typeof CHOICES)[number]

// ScanFailurePolicy sets what a blocking scan gate does when the scan itself fails.
// It is a platform-wide runtime setting and renders nothing when it cannot be read.
export function ScanFailurePolicy() {
  const { t } = useTranslation('security')
  const { data } = useRuntimeSettings([SCAN_FAILURE_SETTING])
  const save = useSetRuntimeSetting()
  const [weaken, setWeaken] = useState<Choice | null>(null)
  const setting = data?.settings.find((s) => s.key === SCAN_FAILURE_SETTING)
  if (!setting) return null
  const current: Choice = setting.value === 'closed' ? 'closed' : 'open'

  function apply(choice: Choice, confirmWeakening = false) {
    save.mutate(
      { key: SCAN_FAILURE_SETTING, value: choice, confirmWeakening },
      {
        onSuccess: () => {
          setWeaken(null)
          toast.add({ title: t('scanFailure.saved'), type: 'success' })
        },
        onError: (error) => {
          if (error instanceof ResetConfirmationError) {
            setWeaken(choice)
            return
          }
          toast.add({
            title: t('scanFailure.error'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-md border border-border p-3">
      <div
        role="radiogroup"
        aria-labelledby="scan-failure-label"
        className="flex flex-wrap items-center gap-x-4 gap-y-1"
      >
        <span id="scan-failure-label" className="text-sm font-medium">
          {t('scanFailure.label')}
        </span>
        {CHOICES.map((c) => (
          <label key={c} className="flex items-center gap-1.5 text-sm">
            <input
              type="radio"
              name="scan-failure-policy"
              className="accent-primary"
              checked={current === c}
              disabled={save.isPending}
              onChange={() => apply(c)}
            />
            {t(`scanFailure.${c}`)}
          </label>
        ))}
      </div>
      {weaken !== null && (
        <Button
          size="sm"
          variant="outline"
          disabled={save.isPending}
          onClick={() => apply(weaken, true)}
        >
          {t('scanFailure.confirmWeaken')}
        </Button>
      )}
      <p className="basis-full text-xs text-muted-foreground">
        {t(`scanFailure.${current}Hint`)}
      </p>
    </div>
  )
}
