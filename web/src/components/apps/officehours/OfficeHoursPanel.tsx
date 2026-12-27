import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import {
  useClearOfficeHours,
  useOfficeHours,
  useSetOfficeHours,
  type ScheduleAction,
} from './useOfficeHours'

const ACTIONS: ScheduleAction[] = ['start', 'stop', 'restart']

function browserZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    return 'UTC'
  }
}

function ScheduleRow({
  appName,
  action,
  timezone,
}: {
  appName: string
  action: ScheduleAction
  timezone: string
}) {
  const { t } = useTranslation('officeHours')
  const id = useId()
  const q = useOfficeHours(appName, action)
  const set = useSetOfficeHours(appName, action)
  const clear = useClearOfficeHours(appName, action)
  const saved = q.data?.schedule?.schedule ?? ''
  const [edit, setEdit] = useState<string | null>(null)
  const draft = edit ?? saved
  const setDraft = setEdit
  const onError = (err: Error) =>
    toast.add({ title: err.message, type: 'error' })
  const name = t(`action.${action}`)

  if (q.isPending) return <Skeleton className="h-8 w-full" />
  if (q.isError) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {t('loadError')}
      </p>
    )
  }
  const next = q.data.schedule?.next_run_at
  return (
    <div className="flex flex-wrap items-end gap-2">
      <div className="min-w-48 flex-1 space-y-1">
        <Label htmlFor={id}>{t('scheduleLabel', { action: name })}</Label>
        <Input
          id={id}
          className="font-mono text-xs"
          value={draft}
          placeholder={t('notSet')}
          onChange={(e) => setDraft(e.target.value)}
        />
      </div>
      <Button
        type="button"
        size="sm"
        disabled={set.isPending || draft.trim() === '' || draft === saved}
        onClick={() =>
          set.mutate(
            { schedule: draft.trim(), timezone },
            {
              onSuccess: () =>
                toast.add({ title: t('saved'), type: 'success' }),
              onError,
            },
          )
        }
      >
        {t('save')}
      </Button>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={clear.isPending || saved === ''}
        onClick={() =>
          clear.mutate(undefined, {
            onSuccess: () =>
              toast.add({ title: t('cleared'), type: 'success' }),
            onError,
          })
        }
      >
        {t('clear')}
      </Button>
      {next ? (
        <span className="pb-2 text-xs text-muted-foreground">
          {t('next', { when: formatDateTime(next) })}
        </span>
      ) : null}
    </div>
  )
}

export function OfficeHoursPanel({ appName }: { appName: string }) {
  const { t } = useTranslation('officeHours')
  const tzId = useId()
  const [timezone, setTimezone] = useState(browserZone)
  return (
    <Card>
      <CardHeader className="flex-row flex-wrap items-center justify-between gap-2">
        <div>
          <CardTitle>{t('title')}</CardTitle>
          <p className="text-xs text-muted-foreground">{t('hint')}</p>
        </div>
        <div className="flex items-center gap-2">
          <Label htmlFor={tzId}>{t('timezoneLabel')}</Label>
          <Input
            id={tzId}
            className="h-8 w-44"
            value={timezone}
            onChange={(e) => setTimezone(e.target.value)}
          />
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        {ACTIONS.map((a) => (
          <ScheduleRow
            key={a}
            appName={appName}
            action={a}
            timezone={timezone}
          />
        ))}
      </CardContent>
    </Card>
  )
}

// ref: 8ba28e5bb69f
