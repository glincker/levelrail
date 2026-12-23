import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BellGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { useAbilities } from '@/hooks/useAbilities'
import { PageTemplate } from '../shell/PageTemplate'
import { useOnCallNow, useOnCallSchedules } from '../../queries/oncall'
import { useOnCallPeople } from './oncallUsers'
import { ScheduleCard } from './ScheduleCard'
import { ScheduleDialog } from './ScheduleDialog'

export function OnCallPage() {
  const { t } = useTranslation('oncall')
  const { can } = useAbilities()
  const canWrite = can('write')
  const schedules = useOnCallSchedules()
  const now = useOnCallNow()
  const { users, nameOf } = useOnCallPeople()
  const [creating, setCreating] = useState(false)
  // Week starts at the top of the current hour so the strip stays stable between renders.
  const [from] = useState(() => Math.floor(Date.now() / 3_600_000) * 3_600_000)
  const list = schedules.data ?? []

  return (
    <PageTemplate
      icon={<BellGlassIcon className="size-6" />}
      title={t('title')}
      description={t('description')}
      width="wide"
      actions={
        canWrite ? (
          <Button type="button" onClick={() => setCreating(true)}>
            {t('newSchedule')}
          </Button>
        ) : undefined
      }
    >
      {(now.data ?? []).length > 0 ? (
        <section aria-label={t('now')} className="mb-4 flex flex-wrap gap-3">
          {(now.data ?? []).map((n) => (
            <div
              key={n.schedule_id}
              className="min-w-56 flex-1 rounded-lg border bg-card p-3"
            >
              <div className="flex items-center gap-2 text-xs text-muted-foreground">
                <span
                  aria-hidden="true"
                  className="size-2 rounded-full bg-[var(--chart-series-3)]"
                />
                {t('onCallNow')} · {n.schedule}
                {n.override ? (
                  <Badge variant="outline">{t('override')}</Badge>
                ) : null}
              </div>
              <p className="mt-1 text-lg font-semibold">{nameOf(n.user_id)}</p>
              {n.next.user_id ? (
                <p className="text-xs text-muted-foreground">
                  {t('next', { name: nameOf(n.next.user_id) })}
                </p>
              ) : null}
            </div>
          ))}
        </section>
      ) : null}
      {schedules.isPending ? (
        <TableSkeleton columnCount={3} />
      ) : schedules.isError ? (
        <EmptyState
          kind="error"
          icon={<BellGlassIcon className="size-6" />}
          title={t('error')}
          description={schedules.error.message}
          action={
            <Button onClick={() => void schedules.refetch()}>
              {t('retry')}
            </Button>
          }
        />
      ) : list.length === 0 ? (
        <EmptyState
          icon={<BellGlassIcon className="size-6" />}
          title={t('emptyTitle')}
          description={t('emptyDescription')}
          action={
            canWrite ? (
              <Button type="button" onClick={() => setCreating(true)}>
                {t('newSchedule')}
              </Button>
            ) : null
          }
        />
      ) : (
        <div className="grid gap-4">
          {list.map((s) => (
            <ScheduleCard
              key={s.id}
              schedule={s}
              users={users}
              nameOf={nameOf}
              canWrite={canWrite}
              from={from}
            />
          ))}
        </div>
      )}
      {creating ? (
        <ScheduleDialog
          open
          onOpenChange={setCreating}
          schedule={null}
          users={users}
          nameOf={nameOf}
        />
      ) : null}
    </PageTemplate>
  )
}

// ref: d66afca1cb95
