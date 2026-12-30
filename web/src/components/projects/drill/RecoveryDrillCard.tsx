import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RestoreGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { NativeSelect } from '@/components/ui/native-select'
import { SkeletonLine } from '@/components/kit'
import { LoadError } from '../../LoadError'
import { useCopyToClipboard } from '../../../hooks/useCopyToClipboard'
import { formatDateTime } from '../../../lib/formatDate'
import {
  useCancelDrill,
  useDrill,
  useDrillPlan,
  useDrills,
  useDrillSchedule,
  useSetDrillSchedule,
} from '../../../queries/projectDrill'
import { DrillPlanDialog } from './DrillPlanDialog'
import { drillReport, drillSentence, type DrillT } from './drillText'

const CADENCES = ['off', '7d', '30d'] as const

function Schedule({ projectId }: Readonly<{ projectId: string }>) {
  const { t } = useTranslation('projectDrill')
  const query = useDrillSchedule(projectId)
  const save = useSetDrillSchedule(projectId)
  if (query.isError)
    return (
      <LoadError error={query.error} onRetry={() => void query.refetch()} />
    )
  const schedule = query.data
  if (!schedule?.every) return null
  const custom = !(CADENCES as readonly string[]).includes(schedule.every)
  return (
    <div className="flex flex-wrap items-center gap-2 text-sm">
      <label htmlFor="drill-every">{t('schedule.label')}</label>
      <NativeSelect
        id="drill-every"
        value={schedule.every}
        disabled={save.isPending}
        onChange={(e) => {
          save.mutate(e.target.value)
        }}
      >
        {CADENCES.map((every) => (
          <option key={every} value={every}>
            {t(`schedule.${every}`)}
          </option>
        ))}
        {custom ? (
          <option value={schedule.every}>{schedule.every}</option>
        ) : null}
      </NativeSelect>
      {schedule.every !== 'off' ? (
        <span className="text-xs text-muted-foreground">
          {t('schedule.next', {
            when: schedule.next_due_at
              ? formatDateTime(new Date(schedule.next_due_at))
              : t('unknown'),
          })}
        </span>
      ) : null}
      {schedule.last_error ? (
        <span className="text-xs wrap-anywhere">
          {t('schedule.stopped', { reason: schedule.last_error })}
        </span>
      ) : null}
    </div>
  )
}

/** Proves the project can be brought back, and names what it could not prove. */
export function RecoveryDrillCard({
  projectId,
  projectName,
}: Readonly<{ projectId: string; projectName: string }>) {
  const { t } = useTranslation('projectDrill')
  const text = t as unknown as DrillT
  const drills = useDrills(projectId)
  const plan = useDrillPlan(projectId)
  const latest = drills.data?.[0]
  const running = latest?.status === 'running'
  const detail = useDrill(projectId, latest?.id ?? '', running)
  const cancel = useCancelDrill(projectId)
  const { copied, copy } = useCopyToClipboard()
  const [planning, setPlanning] = useState(false)
  const [cancelling, setCancelling] = useState(false)

  const nothing = plan.data?.items.length === 0 && !latest
  const failed = drills.error ?? plan.error

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <RestoreGlassIcon className="size-5" aria-hidden />
          {t('title')}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {failed ? (
          <LoadError
            error={failed}
            onRetry={() => {
              void drills.refetch()
              void plan.refetch()
            }}
          />
        ) : null}
        {!drills.data ? (
          failed ? null : (
            <SkeletonLine />
          )
        ) : nothing ? (
          <p className="text-sm text-muted-foreground">{t('nothing')}</p>
        ) : (
          <>
            {!latest ? (
              <p className="text-sm">{t('never')}</p>
            ) : detail.data ? (
              <p className="text-sm wrap-anywhere" aria-live="polite">
                {drillSentence(text, detail.data)}
              </p>
            ) : detail.isError ? (
              <LoadError
                error={detail.error}
                onRetry={() => void detail.refetch()}
              />
            ) : (
              <SkeletonLine />
            )}
            {running && detail.data ? (
              <ul aria-label={t('steps')} className="space-y-1">
                {detail.data.items.map((i) => (
                  <li
                    key={`${i.kind}/${i.name}`}
                    className="flex flex-wrap gap-x-2 text-xs"
                  >
                    <span className="font-mono wrap-anywhere">{i.name}</span>
                    <span className="text-muted-foreground">
                      {t(`itemState.${i.state}`)}
                    </span>
                  </li>
                ))}
              </ul>
            ) : null}
            <div className="flex flex-wrap items-center gap-2">
              {running ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    setCancelling(true)
                  }}
                >
                  {t('cancel.button')}
                </Button>
              ) : (
                <Button
                  type="button"
                  size="sm"
                  disabled={!plan.data}
                  onClick={() => {
                    void plan.refetch()
                    setPlanning(true)
                  }}
                >
                  {t('run')}
                </Button>
              )}
              {detail.data && !running ? (
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    void copy(drillReport(text, projectName, detail.data))
                  }}
                >
                  {t(copied ? 'copied' : 'copy')}
                </Button>
              ) : null}
            </div>
            <Schedule projectId={projectId} />
            {drills.data.length > 1 ? (
              <ul aria-label={t('history')} className="space-y-1 text-xs">
                {drills.data.slice(1).map((d) => (
                  <li key={d.id} className="text-muted-foreground">
                    {t('historyRow', {
                      when: formatDateTime(new Date(d.started_at)),
                      status: t(`status.${d.status}`),
                      proven: d.proven,
                      failed: d.failed,
                      notProven: d.not_proven,
                    })}
                  </li>
                ))}
              </ul>
            ) : null}
          </>
        )}
        <p className="text-xs text-muted-foreground">{t('limits')}</p>
      </CardContent>
      {planning && plan.data ? (
        <DrillPlanDialog
          projectId={projectId}
          plan={plan.data}
          onClose={() => {
            setPlanning(false)
          }}
        />
      ) : null}
      <ConfirmDialog
        open={cancelling}
        onOpenChange={setCancelling}
        title={t('cancel.title')}
        description={t('cancel.body')}
        confirmLabel={t('cancel.button')}
        cancelLabel={t('cancel.keep')}
        pending={cancel.isPending}
        onConfirm={() => {
          if (latest)
            cancel.mutate(latest.id, {
              onSuccess: () => {
                setCancelling(false)
              },
            })
        }}
      />
    </Card>
  )
}

// ref: 4705003a0b76
