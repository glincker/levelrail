import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { apiRequest } from '../../lib/apiRequest'
import {
  useSleepScheduleActions,
  useSleepSchedules,
  useUpdateSleepSchedule,
  type SleepSchedule,
} from '../../queries/sleepSchedules'

const DEFAULT_SLEEP = '0 19 * * 1-5'
const DEFAULT_WAKE = '0 7 * * 1-5'

// Shared with `environments hours` in the CLI so both edit one schedule.
const scheduleName = (envId: string) => `hours-${envId}`

function HoursForm({
  envId,
  apps,
  databases,
  current,
}: Readonly<{
  envId: string
  apps: string[]
  databases: string[]
  current: SleepSchedule | undefined
}>) {
  const { t } = useTranslation('environments')
  const { create, remove } = useSleepScheduleActions()
  const update = useUpdateSleepSchedule()
  const [sleepCron, setSleepCron] = useState(
    current?.sleep_cron ?? DEFAULT_SLEEP,
  )
  const [wakeCron, setWakeCron] = useState(current?.wake_cron ?? DEFAULT_WAKE)
  const [timezone, setTimezone] = useState(
    current?.timezone ?? Intl.DateTimeFormat().resolvedOptions().timeZone,
  )
  const pending = create.isPending || update.isPending || remove.isPending
  const error = create.error ?? update.error ?? remove.error
  const complete = sleepCron.trim() && wakeCron.trim() && timezone.trim()

  const save = () => {
    const values = {
      sleep_cron: sleepCron.trim(),
      wake_cron: wakeCron.trim(),
      timezone: timezone.trim(),
      apps,
      databases,
    }
    if (current) {
      update.mutate({ id: current.id, changes: values })
    } else {
      create.mutate({ ...values, name: scheduleName(envId), enabled: true })
    }
  }

  const fields = [
    ['sleep', sleepCron, setSleepCron],
    ['wake', wakeCron, setWakeCron],
    ['timezone', timezone, setTimezone],
  ] as const

  return (
    <div className="grid gap-3">
      <div className="grid gap-3 sm:grid-cols-3">
        {fields.map(([key, value, set]) => (
          <div key={key} className="grid gap-1">
            <Label htmlFor={`env-hours-${key}`}>{t(`hours.${key}`)}</Label>
            <Input
              id={`env-hours-${key}`}
              value={value}
              onChange={(e) => {
                set(e.target.value)
              }}
            />
          </div>
        ))}
      </div>
      <div className="flex flex-wrap gap-2">
        <Button
          size="sm"
          disabled={
            pending || !complete || apps.length + databases.length === 0
          }
          onClick={save}
        >
          {current ? t('hours.update') : t('hours.save')}
        </Button>
        {current ? (
          <ConfirmAction
            trigger={(openConfirm) => (
              <Button
                size="sm"
                variant="outline"
                disabled={pending}
                onClick={openConfirm}
              >
                {t('hours.remove')}
              </Button>
            )}
            title={t('hours.removeTitle')}
            consequences={[t('hours.removeConsequence')]}
            confirmLabel={t('hours.remove')}
            pending={remove.isPending}
            error={remove.error?.message}
            onConfirm={(close) => {
              remove.mutate(current.id, { onSuccess: close })
            }}
          />
        ) : null}
      </div>
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : null}
    </div>
  )
}

/** Sleeps everything in an environment outside work hours. */
export function EnvironmentHoursCard({
  envId,
  apps,
}: Readonly<{ envId: string; apps: string[] }>) {
  const { t } = useTranslation('environments')
  const schedules = useSleepSchedules()
  // Not the global list: that one follows the sidebar's environment scope.
  const databases = useQuery({
    queryKey: ['environment-hours-databases', envId],
    queryFn: () =>
      apiRequest<{ name: string }[]>(
        `/api/v1/databases?environment=${encodeURIComponent(envId)}`,
        { fallbackMessage: 'fetch databases failed' },
      ),
    retry: false,
  })
  const failure = schedules.error ?? databases.error
  const names = databases.data?.map((d) => d.name) ?? []
  const current = schedules.data?.find((s) => s.name === scheduleName(envId))
  const members = [...apps, ...names]

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('hours.title')}</CardTitle>
        <CardDescription>{t('hours.description')}</CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">
        {failure ? (
          <LoadError
            error={failure}
            onRetry={() => {
              void schedules.refetch()
              void databases.refetch()
            }}
          />
        ) : schedules.data && databases.data ? (
          <>
            <p className="text-sm break-words text-muted-foreground">
              {members.length === 0
                ? t('hours.empty')
                : t('hours.covers', { names: members.join(', ') })}
            </p>
            <HoursForm
              key={current?.id ?? 'new'}
              envId={envId}
              apps={apps}
              databases={names}
              current={current}
            />
          </>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 602304b28da0
