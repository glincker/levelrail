import { formatDate } from '@/lib/formatDate'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import {
  useNodeTransfer,
  useSetTransferPlan,
  type NodeTransfer,
} from '../../queries/nodeTransfer'

const GB = 1_000_000_000
// Limits mirror internal/api/node_transfer.go.
const MAX_ALLOWANCE_GB = 1_000_000
const MAX_BILLING_DAY = 28

function isWholeBetween(value: string, min: number, max: number) {
  const n = Number(value)
  return value.trim() !== '' && Number.isInteger(n) && n >= min && n <= max
}

function PlanForm({
  nodeId,
  transfer,
}: Readonly<{ nodeId: string; transfer: NodeTransfer }>) {
  const { t } = useTranslation('nodeTransfer')
  const save = useSetTransferPlan(nodeId)
  const [allowance, setAllowance] = useState(
    transfer.allowance_gb ? String(transfer.allowance_gb) : '',
  )
  const [day, setDay] = useState(String(transfer.billing_day))
  const [total, setTotal] = useState(transfer.direction === 'total')
  // Blank is only safe with no stored allowance, otherwise it would clear it.
  const allowanceValid =
    allowance === ''
      ? !transfer.allowance_gb
      : isWholeBetween(allowance, 0, MAX_ALLOWANCE_GB)
  const dayValid = isWholeBetween(day, 1, MAX_BILLING_DAY)

  return (
    <form
      className="flex flex-wrap items-end gap-3"
      noValidate
      onSubmit={(e) => {
        e.preventDefault()
        if (!allowanceValid || !dayValid) return
        save.mutate(
          {
            allowance_gb: Number(allowance),
            billing_day: Number(day),
            direction: total ? 'total' : 'outbound',
          },
          {
            onSuccess: () => toast.add({ title: t('saved'), type: 'success' }),
            onError: (err: Error) =>
              toast.add({
                title: t('failed'),
                description: err.message,
                type: 'error',
              }),
          },
        )
      }}
    >
      <label className="space-y-1 text-xs">
        <span>{t('allowance')}</span>
        <Input
          type="number"
          min={0}
          value={allowance}
          aria-invalid={!allowanceValid}
          onChange={(e) => setAllowance(e.target.value)}
        />
      </label>
      <label className="space-y-1 text-xs">
        <span>{t('billingDay')}</span>
        <Input
          type="number"
          min={1}
          max={28}
          value={day}
          aria-invalid={!dayValid}
          onChange={(e) => setDay(e.target.value)}
        />
      </label>
      <label className="flex items-center gap-2 text-xs">
        <input
          type="checkbox"
          checked={total}
          onChange={(e) => setTotal(e.target.checked)}
        />
        {t('countBoth')}
      </label>
      <Button
        type="submit"
        size="sm"
        disabled={save.isPending || !allowanceValid || !dayValid}
      >
        {t('save')}
      </Button>
      {allowanceValid ? null : (
        <p className="w-full text-sm text-destructive" role="alert">
          {t('allowanceRule')}
        </p>
      )}
      {dayValid ? null : (
        <p className="w-full text-sm text-destructive" role="alert">
          {t('billingDayRule')}
        </p>
      )}
    </form>
  )
}

// Monthly transfer against the provider allowance of one server.
export function TransferCard({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t, i18n } = useTranslation('nodeTransfer')
  const { data } = useNodeTransfer(nodeId)
  if (!data?.tracked) return null
  const gb = (bytes: number) =>
    new Intl.NumberFormat(i18n.language, { maximumFractionDigits: 1 }).format(
      bytes / GB,
    )

  return (
    <section className="space-y-3 rounded-lg border border-border p-4">
      <h3 className="text-sm font-medium">{t('title')}</h3>
      <p className={data.warn ? 'text-tone-danger text-lg' : 'text-lg'}>
        {t('used', { used: gb(data.used_bytes) })}
      </p>
      {data.forecast_bytes === undefined ? null : (
        <p className="text-sm text-muted-foreground">
          {t('forecast', {
            forecast: gb(data.forecast_bytes),
            date: formatDate(data.period_end),
          })}
        </p>
      )}
      <PlanForm nodeId={nodeId} transfer={data} />
    </section>
  )
}

// ref: f042112f97b9
