import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { toast } from '@/components/ui/toast'
import {
  useDeleteOnCallSchedule,
  type OnCallSchedule,
} from '../../queries/oncall'
import type { UserResource } from '../../queries/users'
import { OverrideForm } from './OverrideForm'
import { OverrideRow } from './OverrideRow'
import { ScheduleDialog } from './ScheduleDialog'
import { WeekStrip } from './WeekStrip'

const ReachCheck = lazy(() => import('./ReachCheck'))

export function ScheduleCard({
  schedule,
  users,
  nameOf,
  canWrite,
  from,
}: Readonly<{
  schedule: OnCallSchedule
  users: UserResource[]
  nameOf: (id: string) => string
  canWrite: boolean
  from: number
}>) {
  const { t } = useTranslation('oncall')
  const del = useDeleteOnCallSchedule()
  const [editing, setEditing] = useState(false)
  const [err, setErr] = useState<string | null>(null)
  const memberIds = schedule.members.map((m) => m.user_id)

  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center gap-2">
        <CardTitle className="text-base">{schedule.name}</CardTitle>
        <Badge variant={schedule.enabled ? 'success' : 'muted'}>
          {schedule.enabled ? t('enabled') : t('disabled')}
        </Badge>
        <Badge variant="outline">
          {t(schedule.handoff === 'daily' ? 'daily' : 'weekly')}
        </Badge>
        <Badge variant="outline">{schedule.timezone}</Badge>
        {schedule.app ? <Badge variant="outline">{schedule.app}</Badge> : null}
        {canWrite ? (
          <div className="ml-auto flex items-center gap-1">
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => setEditing(true)}
            >
              {t('edit')}
            </Button>
            <ConfirmAction
              title={t('deleteTitle', { name: schedule.name })}
              consequences={[t('deleteConsequence')]}
              confirmLabel={t('delete')}
              pendingLabel={t('deleting')}
              pending={del.isPending}
              error={err}
              onOpenChange={() => {
                del.reset()
                setErr(null)
              }}
              onConfirm={(close) => {
                del.mutate(schedule.id, {
                  onSuccess: () => {
                    toast.add({ title: t('deleted'), type: 'success' })
                    close()
                  },
                  onError: (e) => setErr(e.message),
                })
              }}
              trigger={(open) => (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={open}
                >
                  {t('delete')}
                </Button>
              )}
            />
          </div>
        ) : null}
      </CardHeader>
      <CardContent className="space-y-3">
        <WeekStrip schedule={schedule} nameOf={nameOf} from={from} />
        {schedule.enabled ? (
          <Suspense fallback={null}>
            <ReachCheck
              schedule={schedule}
              users={users}
              nameOf={nameOf}
              canWrite={canWrite}
            />
          </Suspense>
        ) : null}
        {schedule.overrides.length > 0 ? (
          <ul className="grid gap-1">
            {schedule.overrides.map((o) => (
              <OverrideRow
                key={o.id}
                scheduleId={schedule.id}
                override={o}
                name={nameOf(o.user_id)}
                canWrite={canWrite}
              />
            ))}
          </ul>
        ) : null}
        {canWrite && memberIds.length > 0 ? (
          <OverrideForm
            scheduleId={schedule.id}
            memberIds={memberIds}
            users={users}
            nameOf={nameOf}
          />
        ) : null}
      </CardContent>
      {editing ? (
        <ScheduleDialog
          open
          onOpenChange={setEditing}
          schedule={schedule}
          users={users}
          nameOf={nameOf}
        />
      ) : null}
    </Card>
  )
}

// ref: 84348cae51b7
