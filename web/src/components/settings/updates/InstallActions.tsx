import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { toast } from '@/components/ui/toast'
import { selfUpgradePlanQueryOptions } from '@/queries/selfUpgrade'
import {
  scheduleQueryOptions,
  useCancelSchedule,
} from '@/queries/upgradeSchedule'
import { ScheduleUpgradeDialog } from '../ScheduleUpgradeDialog'
import { upgradeBlockReason } from '../upgradeBlockReason'
import { UpdateActionBar, type UpdateActionBarProps } from './UpdateActionBar'

/** InstallActions adds the scheduling side to the action bar: plan it, move it or cancel it. */
export function InstallActions({
  canSchedule,
  ...bar
}: Omit<UpdateActionBarProps, 'schedule' | 'onCancelSchedule'> & {
  /** False when this server cannot install on its own, so a schedule makes no sense. */
  canSchedule: boolean
}) {
  const plan = useQuery({
    ...selfUpgradePlanQueryOptions(''),
    enabled: canSchedule,
  })
  const schedule = useQuery(scheduleQueryOptions())
  const cancel = useCancelSchedule()
  const [open, setOpen] = useState(false)
  const active = schedule.data?.active ?? null
  const data = canSchedule ? plan.data : undefined
  return (
    <>
      <UpdateActionBar
        {...bar}
        schedule={
          data
            ? {
                replacing: active !== null,
                disabled:
                  upgradeBlockReason(data) !== null ||
                  schedule.data?.available === false,
                onClick: () => setOpen(true),
              }
            : undefined
        }
        onCancelSchedule={
          active?.state === 'pending' || active?.state === 'blocked'
            ? () =>
                cancel.mutate(undefined, {
                  onError: (e) =>
                    toast.add({ title: e.message, type: 'error' }),
                })
            : undefined
        }
      />
      {data ? (
        <ScheduleUpgradeDialog
          open={open}
          onOpenChange={setOpen}
          target={data.target_version}
          breaking={data.breaking}
          serverTimezone={schedule.data?.server_timezone ?? 'UTC'}
          nextWindow={schedule.data?.next_window ?? null}
          replacing={active !== null}
        />
      ) : null}
    </>
  )
}

// ref: 1ece80c0634d
