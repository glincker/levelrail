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

  return (
    <form
      className="flex flex-wrap items-end gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(
          {
            allowance_gb: Number(allowance) || 0,
            billing_day: Number(day) || 1,
            direction: total ? 'total' : 'outbound',
          },
          {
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
      <Button type="submit" size="sm" disabled={save.isPending}>
        {t('save')}
      </Button>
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
            date: new Date(data.period_end).toLocaleDateString(i18n.language),
          })}
        </p>
      )}
      <PlanForm nodeId={nodeId} transfer={data} />
    </section>
  )
}

// ref: f042112f97b9
