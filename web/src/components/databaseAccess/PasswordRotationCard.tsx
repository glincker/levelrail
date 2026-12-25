import { Suspense, lazy, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon, RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import {
  useDatabasePasswordRotation,
  useSetDatabasePasswordInterval,
  type DatabasePasswordRotation,
} from '../../queries/databasePasswordRotation'
import { formatDate } from '@/lib/formatDate'

const RotatePasswordDialog = lazy(
  () => import('./passwordCopies/RotatePasswordDialog'),
)
const RotationWaiting = lazy(() => import('./passwordCopies/RotationWaiting'))

const STATE_VARIANT = {
  idle: 'success',
  pending: 'warning',
  failed: 'destructive',
} as const

function ScheduleForm({
  databaseName,
  status,
}: Readonly<{ databaseName: string; status: DatabasePasswordRotation }>) {
  const { t } = useTranslation('databaseAccess')
  const save = useSetDatabasePasswordInterval(databaseName)
  const [days, setDays] = useState(String(status.interval_days))
  const value = Number.parseInt(days, 10)
  const valid = Number.isInteger(value) && value >= 0 && value <= 3650

  return (
    <form
      className="flex flex-wrap items-end gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(value, {
          onSuccess: () =>
            toast.add({ title: t('rotation.scheduleSaved'), type: 'success' }),
          onError: (error) =>
            toast.add({ title: error.message, type: 'error' }),
        })
      }}
    >
      <Field className="w-44">
        <FieldLabel htmlFor="db-rotation-days">
          {t('rotation.scheduleLabel')}
        </FieldLabel>
        <Input
          id="db-rotation-days"
          type="number"
          min={0}
          max={3650}
          value={days}
          onChange={(e) => setDays(e.target.value)}
        />
      </Field>
      <Button type="submit" size="sm" disabled={!valid || save.isPending}>
        {save.isPending ? t('rotation.scheduleSaving') : t('rotation.schedule')}
      </Button>
      <p className="basis-full text-xs text-muted-foreground">
        {status.interval_days > 0 && status.next_due
          ? t('rotation.scheduleNext', {
              days: status.interval_days,
              date: formatDate(new Date(status.next_due)),
            })
          : t('rotation.scheduleOff')}
      </p>
    </form>
  )
}

/** PasswordRotationCard shows the owner password's age and rotates it with a preview of the apps that restart. */
export function PasswordRotationCard({
  databaseName,
  engine,
}: Readonly<{ databaseName: string; engine?: string }>) {
  const { t } = useTranslation('databaseAccess')
  const { data: status } = useDatabasePasswordRotation(databaseName)
  const [open, setOpen] = useState(false)

  if (!status) return null

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <div className="hidden size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground @md:flex">
              <KeyGlassIcon className="size-5" aria-hidden="true" />
            </div>
            <div>
              <CardTitle>{t('rotation.title')}</CardTitle>
              <CardDescription>{t('rotation.description')}</CardDescription>
            </div>
          </div>
          {status.supported ? (
            <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
              <RefreshCwGlassIcon className="size-5" aria-hidden="true" />
              {t('rotation.rotate')}
            </Button>
          ) : null}
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {!status.supported ? (
          <Alert>
            <AlertTitle>{t('rotation.unsupportedTitle')}</AlertTitle>
            <AlertDescription>{t('rotation.unsupportedBody')}</AlertDescription>
          </Alert>
        ) : (
          <>
            <div className="flex flex-wrap items-center gap-3 text-sm">
              <span>
                {status.last_changed_at && status.age_days !== undefined
                  ? t('rotation.age', { count: status.age_days })
                  : t('rotation.ageUnknown')}
              </span>
              <Badge variant={STATE_VARIANT[status.state]}>
                {t(`rotation.state.${status.state}`)}
              </Badge>
            </div>
            {status.state === 'pending' ? (
              <Alert>
                <AlertDescription>{t('rotation.pendingBody')}</AlertDescription>
              </Alert>
            ) : null}
            {status.state === 'failed' ? (
              <Alert variant="destructive">
                <AlertDescription>
                  {t('rotation.failedBody', {
                    reason: t(`rotation.reason.${status.last_error ?? ''}`, {
                      defaultValue: t('rotation.reason.unknown'),
                    }),
                  })}
                </AlertDescription>
              </Alert>
            ) : null}
            {status.waiting ? (
              <Suspense fallback={null}>
                <RotationWaiting
                  reason={status.waiting}
                  onReview={() => setOpen(true)}
                />
              </Suspense>
            ) : null}
            <ScheduleForm
              key={`${status.interval_days}:${status.next_due ?? ''}`}
              databaseName={databaseName}
              status={status}
            />
          </>
        )}
      </CardContent>
      {open ? (
        <Suspense fallback={null}>
          <RotatePasswordDialog
            databaseName={databaseName}
            engine={engine}
            onClose={() => setOpen(false)}
          />
        </Suspense>
      ) : null}
    </Card>
  )
}
