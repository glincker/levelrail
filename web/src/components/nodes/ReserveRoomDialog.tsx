import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { formatCores, formatSize } from '../../lib/format'
import {
  bytesToGib,
  coresToMilli,
  gibToBytes,
  milliToCores,
  presetText,
  PURPOSE_RE,
  reservePlan,
  type NodeRoom,
} from '../../lib/reserveRoom'
import {
  useSetNodeReservation,
  type NodeReservation,
  type NodeReservations,
} from '../../queries/nodeReservations'

const PRESETS = [10, 20]
const DEFAULT_PURPOSE = 'headroom'

function freePurpose(taken: string[]): string {
  let name = DEFAULT_PURPOSE
  for (let i = 2; taken.includes(name); i++) name = `${DEFAULT_PURPOSE}-${i}`
  return name
}

function EffectRow({
  label,
  before,
  after,
  total,
  limit,
}: Readonly<{
  label: string
  before: string
  after: string
  total: string
  limit: string
}>) {
  const { t } = useTranslation(['nodes', 'nodeReserve'])
  return (
    <div className="flex flex-wrap justify-between gap-x-4 gap-y-1">
      <dt className="font-medium">{label}</dt>
      <dd className="text-muted-foreground tabular-nums">
        {t('nodeReserve:effect', { before, after, total, limit })}
      </dd>
    </div>
  )
}

// Add or change one named reservation. An edit keeps its name, since the name is the identity.
export function ReserveRoomDialog({
  nodeId,
  data,
  room,
  entry,
  onClose,
}: Readonly<{
  nodeId: string
  data: NodeReservations
  room: NodeRoom
  entry: NodeReservation | null
  onClose: () => void
}>) {
  const { t } = useTranslation(['nodes', 'nodeReserve'])
  const save = useSetNodeReservation(nodeId)
  const [purpose, setPurpose] = useState(
    () =>
      entry?.purpose ?? freePurpose(data.reservations.map((r) => r.purpose)),
  )
  const [cpu, setCpu] = useState(() => milliToCores(entry?.cpu_milli ?? 0))
  const [memory, setMemory] = useState(() =>
    bytesToGib(entry?.memory_bytes ?? 0),
  )

  const milli = coresToMilli(cpu)
  const bytes = gibToBytes(memory)
  const purposeOk = PURPOSE_RE.test(purpose)
  const plan = reservePlan(data, room, purpose, {
    cpu: milli ?? 0,
    memory: bytes ?? 0,
  })
  const empty = milli === 0 && bytes === 0
  const ready =
    purposeOk && milli !== null && bytes !== null && !empty && !plan.overLimit
  const { capacity, free } = room
  const { after, limit, total } = plan
  // The refetch after a save brings the new entry in, which is not a name clash.
  const replaces = entry === null && !save.isPending ? plan.replaced : undefined

  const cores = (v: number) => formatCores(Math.max(v, 0) / 1000)
  const size = (v: number) => formatSize(Math.max(v, 0))

  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (!ready || save.isPending) return
    save.mutate(
      { purpose, cpu_milli: milli, memory_bytes: bytes },
      {
        onSuccess: () => {
          toast.add({
            title: t('nodeReserve:saved', { purpose }),
            type: 'success',
          })
          onClose()
        },
      },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      keepOpenOnOutsidePress
      focusBody
      size="md"
      title={entry ? t('nodeReserve:editTitle') : t('nodeReserve:addTitle')}
      subtitle={t('nodeReserve:placementOnly')}
    >
      <form className="space-y-4" onSubmit={submit} noValidate>
        <div className="grid gap-3 sm:grid-cols-3">
          <Field data-invalid={!purposeOk}>
            <FieldLabel htmlFor="reserve-purpose">
              {t('nodeReserve:purpose')}
            </FieldLabel>
            <Input
              id="reserve-purpose"
              value={purpose}
              readOnly={entry !== null}
              autoComplete="off"
              spellCheck={false}
              aria-invalid={!purposeOk}
              onChange={(e) => setPurpose(e.target.value)}
            />
          </Field>
          <Field data-invalid={milli === null}>
            <FieldLabel htmlFor="reserve-cpu">
              {t('nodeReserve:cpuCores')}
            </FieldLabel>
            <Input
              id="reserve-cpu"
              inputMode="decimal"
              autoComplete="off"
              value={cpu}
              aria-invalid={milli === null}
              onChange={(e) => setCpu(e.target.value)}
            />
          </Field>
          <Field data-invalid={bytes === null}>
            <FieldLabel htmlFor="reserve-memory">
              {t('nodeReserve:memoryGib')}
            </FieldLabel>
            <Input
              id="reserve-memory"
              inputMode="decimal"
              autoComplete="off"
              value={memory}
              aria-invalid={bytes === null}
              onChange={(e) => setMemory(e.target.value)}
            />
          </Field>
        </div>

        {capacity ? (
          <div className="flex flex-wrap gap-2">
            {PRESETS.map((percent) => (
              <Button
                key={percent}
                type="button"
                size="sm"
                variant="outline"
                onClick={() => {
                  const next = presetText(capacity, percent)
                  setCpu(next.cpu)
                  setMemory(next.memory)
                }}
              >
                {t('nodeReserve:preset', { percent })}
              </Button>
            ))}
          </div>
        ) : null}

        {purposeOk ? null : (
          <FieldError>{t('nodeReserve:purposeInvalid')}</FieldError>
        )}
        {milli === null || bytes === null ? (
          <FieldError>{t('nodeReserve:amountInvalid')}</FieldError>
        ) : null}
        {empty ? (
          <FieldDescription>{t('nodeReserve:amountMissing')}</FieldDescription>
        ) : null}

        {free && after && limit ? (
          <dl className="space-y-1 rounded-lg border p-3 text-sm">
            <EffectRow
              label={t('allocation.dimension.cpu')}
              before={cores(free.cpu)}
              after={cores(after.cpu)}
              total={cores(total.cpu)}
              limit={cores(limit.cpu)}
            />
            <EffectRow
              label={t('allocation.dimension.memory')}
              before={size(free.memory)}
              after={size(after.memory)}
              total={size(total.memory)}
              limit={size(limit.memory)}
            />
          </dl>
        ) : (
          <Alert>
            <AlertDescription>{t('nodeReserve:unknownSize')}</AlertDescription>
          </Alert>
        )}

        {replaces ? (
          <Alert>
            <AlertDescription>
              {t('nodeReserve:replaces', {
                purpose: replaces.purpose,
                cpu: cores(replaces.cpu_milli),
                memory: size(replaces.memory_bytes),
              })}
            </AlertDescription>
          </Alert>
        ) : null}
        {plan.overLimit ? (
          <Alert variant="destructive">
            <AlertDescription>
              {t('nodeReserve:overLimit', { percent: data.max_percent })}
            </AlertDescription>
          </Alert>
        ) : plan.overFree ? (
          <Alert>
            <AlertDescription>{t('nodeReserve:overFree')}</AlertDescription>
          </Alert>
        ) : null}
        {save.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{save.error.message}</AlertDescription>
          </Alert>
        ) : null}

        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('nodeReserve:cancel')}
          </Button>
          <Button type="submit" writeAction disabled={!ready || save.isPending}>
            {save.isPending
              ? t('nodeReserve:saving')
              : replaces
                ? t('nodeReserve:replace')
                : t('nodeReserve:save')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 9542b4b903bf
