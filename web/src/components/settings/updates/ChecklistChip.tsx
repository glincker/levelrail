import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { toast } from '@/components/ui/toast'
import {
  selfUpgradePlanQueryOptions,
  selfUpgradeStatusQueryOptions,
} from '@/queries/selfUpgrade'
import { preflightQueryOptions } from '@/queries/updates'
import { useBackupNow, useRecheckPreflight } from '@/queries/upgradeSchedule'
import { HostStepsDialog } from './HostStepsDialog'
import { upgradeBlockers } from './upgradePoints'

/** ChecklistChip opens the same fix list as the hero, so the reason itself is not repeated. */
export function ChecklistChip({
  updateAvailable,
}: {
  updateAvailable: boolean
}) {
  const { t } = useTranslation('updates')
  const [open, setOpen] = useState(false)
  const upgrade = useQuery(selfUpgradeStatusQueryOptions())
  const preflight = useQuery(preflightQueryOptions())
  const plan = useQuery({
    ...selfUpgradePlanQueryOptions(''),
    enabled: updateAvailable,
  })
  const backup = useBackupNow()
  const recheck = useRecheckPreflight()
  const install = upgrade.data?.install
  const all = upgradeBlockers({
    preflight: preflight.data,
    plan: plan.data,
    install,
  })
  // With nothing to install, only what stops every future update matters.
  const blockers = updateAvailable
    ? all
    : all.filter((b) => b.action === 'host')
  // Stays mounted while open, so clearing the last item shows the done state.
  if (blockers.length === 0 && !open) return null
  const fail = (e: Error) => toast.add({ title: e.message, type: 'error' })
  return (
    <>
      <button
        type="button"
        aria-haspopup="dialog"
        onClick={() => setOpen(true)}
        className="inline-flex h-5 items-center gap-1 rounded-full border border-tone-warning-border bg-tone-warning-soft px-2 text-xs font-medium text-tone-warning outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:min-h-8"
      >
        <TriangleAlertGlassIcon aria-hidden="true" className="size-3" />
        {t('fix.count', { count: blockers.length })}
      </button>
      <HostStepsDialog
        open={open}
        onOpenChange={setOpen}
        install={install}
        blockers={blockers}
        plan={plan.data}
        backingUp={backup.isPending}
        onBackup={() => backup.mutate(undefined, { onError: fail })}
        rechecking={recheck.isPending}
        onRecheck={() => {
          recheck.mutate()
          void upgrade.refetch()
          if (updateAvailable) void plan.refetch()
        }}
      />
    </>
  )
}

// ref: 1c82041f1832
