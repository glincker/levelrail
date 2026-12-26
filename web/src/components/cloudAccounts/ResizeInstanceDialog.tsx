import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useDebouncedValue } from '../../hooks/useDebouncedValue'
import { formatMoney } from '../../lib/cloudSpend'
import { useCloudPriceEstimate } from '../../queries/cloudAccounts'
import type { CloudInstance, CloudResizeInput } from '../../types/cloudAccounts'

// Example size, not translatable text.
const EX_TYPE = 't3.medium'

export function ResizeInstanceDialog({
  instance,
  provider,
  priceAccountId = '',
  byType,
  pending,
  error,
  onOpenChange,
  onSubmit,
}: Readonly<{
  instance: CloudInstance | null
  provider: string
  /** Set when the caller may read spend, so AWS sizes can be priced. */
  priceAccountId?: string
  /** The driver resizes by instance type; otherwise by ocpus and memory. */
  byType: boolean
  pending: boolean
  error: string | null
  onOpenChange: (open: boolean) => void
  onSubmit: (spec: CloudResizeInput) => void
}>) {
  const { t } = useTranslation('cloudAccounts')
  const uid = useId()
  const [type, setType] = useState('')
  const [ocpus, setOcpus] = useState('')
  const [mem, setMem] = useState('')
  if (!instance) return null
  const spec: CloudResizeInput = byType
    ? { instance_type: type.trim() }
    : { ocpus: Number(ocpus), memory_gb: Number(mem) }
  const valid = byType
    ? type.trim() !== ''
    : Number(ocpus) > 0 && Number(mem) > 0
  return (
    <ModalShell open onOpenChange={onOpenChange} size="sm" focusBody>
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t('instances.resize.title', {
              name: instance.name || instance.id,
            })}
          </DialogTitle>
          <DialogDescription>
            {t('instances.resize.current', { shape: instance.shape })}
          </DialogDescription>
        </ModalHeader>
        {provider === 'oracle' ? (
          <Alert variant="warning">
            <AlertDescription>
              {t('instances.resize.oracleReboot')}
            </AlertDescription>
          </Alert>
        ) : null}
        <form
          className="grid gap-3 sm:grid-cols-2"
          onSubmit={(e) => {
            e.preventDefault()
            if (valid) onSubmit(spec)
          }}
        >
          {byType ? (
            <div className="space-y-1 sm:col-span-2">
              <Label htmlFor={`${uid}-type`}>
                {t('instances.resize.type')}
              </Label>
              <Input
                id={`${uid}-type`}
                value={type}
                placeholder={EX_TYPE}
                className="font-mono"
                onChange={(e) => {
                  setType(e.target.value)
                }}
              />
            </div>
          ) : (
            <>
              <div className="space-y-1">
                <Label htmlFor={`${uid}-ocpus`}>
                  {t('instances.resize.ocpus')}
                </Label>
                <Input
                  id={`${uid}-ocpus`}
                  inputMode="decimal"
                  value={ocpus}
                  onChange={(e) => {
                    setOcpus(e.target.value)
                  }}
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${uid}-mem`}>
                  {t('instances.resize.memory')}
                </Label>
                <Input
                  id={`${uid}-mem`}
                  inputMode="decimal"
                  value={mem}
                  onChange={(e) => {
                    setMem(e.target.value)
                  }}
                />
              </div>
            </>
          )}
          {byType && provider === 'aws' && priceAccountId !== '' ? (
            <PriceEstimate
              accountId={priceAccountId}
              region={instance.region}
              current={instance.shape}
              next={type.trim()}
            />
          ) : null}
          {error ? (
            <p role="alert" className="text-sm text-destructive sm:col-span-2">
              {error}
            </p>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                onOpenChange(false)
              }}
            >
              {t('instances.cancel')}
            </Button>
            <Button type="submit" disabled={!valid || pending}>
              {t('instances.resize.confirm')}
            </Button>
          </ModalFooter>
        </form>
      </div>
    </ModalShell>
  )
}

const PRICE_DEBOUNCE_MS = Number(
  import.meta.env.VITE_PRICE_ESTIMATE_DEBOUNCE_MS ?? 500,
)

function PriceEstimate({
  accountId,
  region,
  current,
  next,
}: Readonly<{
  accountId: string
  region: string
  current: string
  next: string
}>) {
  const { t, i18n } = useTranslation('cloudAccounts')
  const type = useDebouncedValue(next, PRICE_DEBOUNCE_MS)
  const after = useCloudPriceEstimate(accountId, region, type)
  const before = useCloudPriceEstimate(accountId, region, type ? current : '')
  if (type === '' || after.isPending) return null
  if (after.isError)
    return (
      <p role="status" className="text-xs text-muted-foreground sm:col-span-2">
        {t('instances.resize.priceUnknown')}
      </p>
    )
  const money = (v: number) =>
    formatMoney(v, after.data.currency, i18n.language)
  const delta =
    before.data?.currency === after.data.currency
      ? after.data.monthly - before.data.monthly
      : 0
  return (
    <div role="status" className="space-y-0.5 text-sm sm:col-span-2">
      <p>
        {t('instances.resize.priceNew', {
          type,
          amount: money(after.data.monthly),
        })}
      </p>
      {delta !== 0 ? (
        <p className="font-medium">
          {t(
            delta > 0
              ? 'instances.resize.priceMore'
              : 'instances.resize.priceLess',
            { amount: money(Math.abs(delta)), current },
          )}
        </p>
      ) : null}
      <p className="text-xs text-muted-foreground">
        {t('instances.resize.priceNote')}
      </p>
    </div>
  )
}
