import { Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { parseRecipients, recipientProblem } from '../lib/controlPlaneDr'
import { useStorageDestinationsOptional } from '../queries/storage'
import { ControlPlaneDrKeygen } from './ControlPlaneDrKeygen'
import { CreateStorageDestinationDialog } from './CreateStorageDestinationDialog'
import {
  useUpdateControlPlaneDr,
  type ControlPlaneDr,
} from '../queries/controlPlaneDr'

const NONE = '__none__'

function NumberField({
  id,
  label,
  value,
  onChange,
}: {
  id: string
  label: string
  value: string
  onChange: (v: string) => void
}) {
  return (
    <Field>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Input
        id={id}
        type="number"
        min={0}
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
    </Field>
  )
}

export function ControlPlaneDrSettings({ status }: { status: ControlPlaneDr }) {
  const destinationsQuery = useStorageDestinationsOptional()
  const destinations = destinationsQuery.data ?? []
  const update = useUpdateControlPlaneDr()
  const { t } = useTranslation('controlPlaneReplica')
  const [copyTarget, setCopyTarget] = useState(status.copy?.target_id ?? '')
  const [includeCerts, setIncludeCerts] = useState(status.include_certs ?? true)
  const [enabled, setEnabled] = useState(status.enabled)
  const [picked, setTarget] = useState<string | null>(null)
  const [adding, setAdding] = useState(false)
  // The only destination is preselected, and saved only by Save.
  const sole = destinations.length === 1 ? (destinations[0]?.id ?? '') : ''
  const target = picked ?? (status.target_id || sole)
  const [escrowTarget, setEscrowTarget] = useState(status.escrow_target_id)
  const [recipients, setRecipients] = useState(status.recipients.join('\n'))
  const [schedule, setSchedule] = useState(status.schedule)
  const [drillSchedule, setDrillSchedule] = useState(status.drill_schedule)
  const [daily, setDaily] = useState(String(status.retain_daily))
  const [weekly, setWeekly] = useState(String(status.retain_weekly))
  const [monthly, setMonthly] = useState(String(status.retain_monthly))

  const parsed = parseRecipients(recipients)
  const problem = recipientProblem(parsed)
  const backupDest = destinations.find((d) => d.id === target)
  const escrowDest = destinations.find((d) => d.id === escrowTarget)
  const sameBucket =
    backupDest !== undefined &&
    escrowDest !== undefined &&
    (backupDest.id === escrowDest.id ||
      (backupDest.bucket === escrowDest.bucket &&
        (backupDest.endpoint ?? '') === (escrowDest.endpoint ?? '')))

  const destSelect = (
    id: string,
    value: string,
    onChange: (v: string) => void,
    allowNone: boolean,
  ) => (
    <Select
      value={value === '' ? NONE : value}
      onValueChange={(v) => {
        if (v !== null) onChange(v === NONE ? '' : v)
      }}
    >
      <SelectTrigger id={id} className="w-full">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {allowNone ? (
          <SelectItem value={NONE}>{t('offsite.none')}</SelectItem>
        ) : null}
        {destinations.map((d) => (
          <SelectItem key={d.id} value={d.id}>
            {d.name} ({d.bucket})
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )

  const form = (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (problem !== null) return
        update.mutate(
          {
            enabled,
            target_id: target,
            recipients: parsed,
            schedule,
            drill_schedule: drillSchedule,
            retain_daily: Number(daily) || 0,
            retain_weekly: Number(weekly) || 0,
            retain_monthly: Number(monthly) || 0,
            escrow_target_id: escrowTarget,
            copy_target_id: copyTarget,
            include_certs: includeCerts,
          },
          {
            onSuccess: () => {
              toast.add({ title: t('drForm.saved'), type: 'success' })
            },
            onError: (err) => {
              toast.add({ title: err.message, type: 'error' })
            },
          },
        )
      }}
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <p className="text-sm font-medium text-foreground">
            {t('drForm.title')}
          </p>
          <p className="text-xs text-muted-foreground">
            {t('drForm.description')}
          </p>
        </div>
        <Switch
          aria-label={t('drForm.enable')}
          checked={enabled}
          onCheckedChange={setEnabled}
        />
      </div>

      <Field>
        <FieldLabel htmlFor="cpdr-target">{t('drForm.destination')}</FieldLabel>
        {destinationsQuery.data === undefined ? (
          destinationsQuery.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {t('drForm.destinationsFailed')}{' '}
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => {
                  void destinationsQuery.refetch()
                }}
              >
                {t('common:actions.retry')}
              </Button>
            </p>
          ) : (
            <p role="status" className="text-sm text-muted-foreground">
              {t('drForm.destinationsLoading')}
            </p>
          )
        ) : destinations.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('drForm.noDestination')}{' '}
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                setAdding(true)
              }}
            >
              {t('drForm.addStorage')}
            </Button>
          </p>
        ) : (
          destSelect('cpdr-target', target, setTarget, true)
        )}
      </Field>

      <Field>
        <FieldLabel htmlFor="cpdr-recipients">
          {t('drForm.recipients')}
        </FieldLabel>
        <Textarea
          id="cpdr-recipients"
          className="font-mono text-xs"
          placeholder="age1..."
          value={recipients}
          onChange={(e) => {
            setRecipients(e.target.value)
          }}
          aria-invalid={problem !== null}
        />
        {problem !== null ? (
          <p className="text-sm text-destructive">
            {t(`recipient.${problem.code}`, problem)}
          </p>
        ) : (
          <p className="text-xs text-muted-foreground">
            {t('drForm.recipientsHelp')}
          </p>
        )}
        <div>
          <ControlPlaneDrKeygen
            onUseRecipient={(key) => {
              setRecipients((cur) =>
                cur.trim() === '' ? key : `${cur.trim()}\n${key}`,
              )
            }}
          />
        </div>
      </Field>

      <div className="grid gap-3 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="cpdr-schedule">
            {t('drForm.schedule')}
          </FieldLabel>
          <Input
            id="cpdr-schedule"
            className="font-mono"
            value={schedule}
            onChange={(e) => {
              setSchedule(e.target.value)
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="cpdr-drill">
            {t('drForm.drillSchedule')}
          </FieldLabel>
          <Input
            id="cpdr-drill"
            className="font-mono"
            value={drillSchedule}
            onChange={(e) => {
              setDrillSchedule(e.target.value)
            }}
          />
        </Field>
      </div>

      <div className="grid gap-3 sm:grid-cols-3">
        <NumberField
          id="cpdr-daily"
          label={t('drForm.keepDaily')}
          value={daily}
          onChange={setDaily}
        />
        <NumberField
          id="cpdr-weekly"
          label={t('drForm.keepWeekly')}
          value={weekly}
          onChange={setWeekly}
        />
        <NumberField
          id="cpdr-monthly"
          label={t('drForm.keepMonthly')}
          value={monthly}
          onChange={setMonthly}
        />
      </div>

      {destinations.length > 0 ? (
        <Field>
          <FieldLabel htmlFor="cpdr-escrow-target">
            {t('drForm.escrowTarget')}
          </FieldLabel>
          {destSelect(
            'cpdr-escrow-target',
            escrowTarget,
            setEscrowTarget,
            true,
          )}
          <p className="text-xs text-muted-foreground">
            {t('drForm.escrowHelp')}
          </p>
          {sameBucket ? (
            <p role="alert" className="text-sm text-destructive">
              {t('drForm.sameBucket')}
            </p>
          ) : null}
        </Field>
      ) : null}

      {destinations.length > 1 || copyTarget !== '' ? (
        <Field>
          <FieldLabel htmlFor="cpdr-copy-target">
            {t('offsite.copyTarget')}
          </FieldLabel>
          {destSelect('cpdr-copy-target', copyTarget, setCopyTarget, true)}
          <p className="text-xs text-muted-foreground">
            {t('offsite.copyHelp')}
          </p>
          {copyTarget !== '' && copyTarget === target ? (
            <p role="alert" className="text-sm text-destructive">
              {t('offsite.copySame')}
            </p>
          ) : null}
        </Field>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <p className="text-sm font-medium text-foreground">
            {t('offsite.certs')}
          </p>
          <p className="text-xs text-muted-foreground">
            {t('offsite.certsHelp')}
          </p>
        </div>
        <Switch
          aria-label={t('offsite.certs')}
          checked={includeCerts}
          onCheckedChange={setIncludeCerts}
        />
      </div>

      <Button type="submit" disabled={update.isPending || problem !== null}>
        {update.isPending ? t('drForm.saving') : t('drForm.save')}
      </Button>
    </form>
  )

  return (
    <>
      {form}
      {adding ? (
        <Suspense fallback={null}>
          <CreateStorageDestinationDialog
            open
            onOpenChange={setAdding}
            onCreated={setTarget}
          />
        </Suspense>
      ) : null}
    </>
  )
}
