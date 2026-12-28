import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useMinuteNow } from '../../hooks/useMinuteNow'
import { validateScheduleAt } from '@/lib/scheduleAt'
import { useAppListOptional } from '@/queries/apps'
import { useScheduleFromCalendar } from '@/queries/deployCalendar'

export function ScheduleFromCalendarDialog({
  initialWhen,
  onClose,
}: {
  initialWhen: string
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('deployCalendar')
  const apps = useAppListOptional()
  const schedule = useScheduleFromCalendar()
  const now = useMinuteNow()
  const [app, setApp] = useState('')
  const [when, setWhen] = useState(initialWhen)
  const [kind, setKind] = useState<'image' | 'ref'>('image')
  const [value, setValue] = useState('')
  const at = validateScheduleAt(when, now)
  const ready = app !== '' && value.trim() !== '' && at.error === null

  return (
    <ModalShell
      open
      size="sm"
      title={t('schedule.title')}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (!ready) return
          schedule.mutate(
            { app, run_at: at.iso, [kind]: value.trim() },
            {
              onSuccess: () => {
                toast.add({ title: t('schedule.done'), type: 'success' })
                onClose()
              },
            },
          )
        }}
      >
        <label className="block space-y-1 text-sm">
          <span>{t('schedule.app')}</span>
          <select
            className="w-full rounded-md border bg-background px-2 py-1.5"
            value={app}
            onChange={(e) => {
              setApp(e.target.value)
            }}
          >
            <option value="">{t('schedule.pickApp')}</option>
            {(apps.data ?? []).map((a) => (
              <option key={a.name} value={a.name}>
                {a.name}
              </option>
            ))}
          </select>
        </label>
        <label className="block space-y-1 text-sm">
          <span>{t('schedule.when')}</span>
          <Input
            type="datetime-local"
            value={when}
            onChange={(e) => {
              setWhen(e.target.value)
            }}
          />
        </label>
        <div className="flex gap-2">
          <select
            aria-label={t('schedule.what')}
            className="rounded-md border bg-background px-2 text-sm"
            value={kind}
            onChange={(e) => {
              setKind(e.target.value === 'ref' ? 'ref' : 'image')
            }}
          >
            <option value="image">{t('schedule.image')}</option>
            <option value="ref">{t('schedule.ref')}</option>
          </select>
          <Input
            aria-label={t(`schedule.${kind}`)}
            value={value}
            onChange={(e) => {
              setValue(e.target.value)
            }}
          />
        </div>
        {at.error === 'past' ? (
          <p className="text-sm text-destructive">{t('schedule.past')}</p>
        ) : null}
        {schedule.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {schedule.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('schedule.cancel')}
          </Button>
          <Button type="submit" disabled={!ready || schedule.isPending}>
            {t('schedule.submit')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 4cb51dfb7c07
