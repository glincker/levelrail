import { formatCalendarDate } from '@/lib/formatDate'
import { ApiError } from '@/lib/apiError'
import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { apiRequest } from '../../lib/apiRequest'
import { useApiMutation } from '../../queries/useApiMutation'

interface PatchWindow {
  enabled: boolean
  weekdays: number[]
  start_hour: number
  hours: number
  timezone?: string
  reboot: boolean
  last_status?: string
  last_detail?: string
}

const DAYS = [0, 1, 2, 3, 4, 5, 6]

export function PatchWindowCard({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation('hostFixes')
  const url = `/api/v1/nodes/${encodeURIComponent(nodeId)}/patch/window`
  const key = ['patch-window', nodeId] as const
  const options = { fallbackMessage: t('window.failed') }
  const current = useQuery({
    queryKey: key,
    queryFn: () => apiRequest<PatchWindow>(url, options),
    retry: false,
  })
  const save = useApiMutation({
    fn: (next: PatchWindow) =>
      apiRequest<PatchWindow>(url, { ...options, method: 'PUT', body: next }),
    invalidate: [key],
  })
  if (
    current.isError &&
    !current.data &&
    !(
      current.error instanceof ApiError &&
      [403, 404, 501].includes(current.error.status)
    )
  ) {
    return (
      <LoadError
        title={t('window.failed')}
        error={current.error}
        onRetry={() => void current.refetch()}
      />
    )
  }
  if (!current.data) return null
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('window.title')}</CardTitle>
      </CardHeader>
      <CardContent>
        <WindowForm
          key={JSON.stringify(current.data)}
          initial={current.data}
          pending={save.isPending}
          onSave={(next) => save.mutate(next)}
        />
        {save.error ? <ApiErrorAlert error={save.error} /> : null}
      </CardContent>
    </Card>
  )
}

function WindowForm({
  initial,
  pending,
  onSave,
}: {
  initial: PatchWindow
  pending: boolean
  onSave: (next: PatchWindow) => void
}) {
  const { t } = useTranslation('hostFixes')
  const [days, setDays] = useState(initial.enabled ? initial.weekdays : [0])
  const [hour, setHour] = useState(initial.enabled ? initial.start_hour : 3)
  const [reboot, setReboot] = useState(initial.reboot)
  // 4 January 2026 is a Sunday.
  const dayName = (d: number) =>
    formatCalendarDate(new Date(2026, 0, 4 + d), {
      weekday: 'short',
    })
  const body = (enabled: boolean): PatchWindow => ({
    enabled,
    weekdays: days,
    start_hour: hour,
    hours: initial.enabled ? initial.hours : 2,
    timezone:
      initial.timezone ?? Intl.DateTimeFormat().resolvedOptions().timeZone,
    reboot,
  })
  return (
    <div className="space-y-3 text-sm">
      <p className="text-muted-foreground">{t('window.hint')}</p>
      <div className="flex flex-wrap gap-3">
        {DAYS.map((d) => (
          <label key={d} className="flex items-center gap-1">
            <Checkbox
              checked={days.includes(d)}
              onCheckedChange={(v) =>
                setDays((s) =>
                  v === true ? [...s, d] : s.filter((x) => x !== d),
                )
              }
            />
            {dayName(d)}
          </label>
        ))}
      </div>
      <label className="flex items-center gap-2">
        {t('window.hour')}
        <Input
          type="number"
          className="w-20"
          min={0}
          max={23}
          value={hour}
          onChange={(e) => setHour(Number(e.target.value))}
        />
      </label>
      <label className="flex items-center gap-2">
        <Checkbox
          checked={reboot}
          onCheckedChange={(v) => setReboot(v === true)}
        />
        {t('window.reboot')}
      </label>
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          size="sm"
          disabled={pending || days.length === 0}
          onClick={() => onSave(body(true))}
        >
          {t('window.save')}
        </Button>
        {initial.enabled ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={pending}
            onClick={() => onSave(body(false))}
          >
            {t('window.off')}
          </Button>
        ) : null}
      </div>
      {initial.last_status ? (
        <p className="break-words text-muted-foreground">
          {t('window.last', {
            status: initial.last_status,
            detail: initial.last_detail,
          })}
        </p>
      ) : null}
    </div>
  )
}

// ref: 600e6da980b8
