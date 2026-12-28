import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { formatBytes } from '../../lib/format'
import { useBackupForecast } from '../../queries/backupForecast'

const money = (cents: number) =>
  new Intl.NumberFormat(undefined, {
    style: 'currency',
    currency: 'USD',
  }).format(cents / 100)

export function TargetForecast({
  targets,
}: Readonly<{ targets: { id: string; name: string }[] }>) {
  const { t } = useTranslation('backupForecast')
  const [open, setOpen] = useState(false)
  const [picked, setPicked] = useState('')
  const [keep, setKeep] = useState('')
  const [capacity, setCapacity] = useState('')
  const id = picked || (targets[0]?.id ?? '')
  const keepCount = Math.max(0, Math.floor(Number(keep) || 0))
  const capacityGB = Math.max(0, Math.floor(Number(capacity) || 0))
  const forecast = useBackupForecast(open ? id : '', keepCount, capacityGB)
  const data = forecast.data

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between gap-2">
        <CardTitle>{t('title')}</CardTitle>
        <Button
          type="button"
          size="sm"
          variant="outline"
          aria-expanded={open}
          onClick={() => {
            setOpen(!open)
          }}
        >
          {t(open ? 'hide' : 'show')}
        </Button>
      </CardHeader>
      {open && (
        <CardContent className="space-y-3 text-sm">
          <div className="flex flex-wrap gap-3">
            <Select
              value={id}
              onValueChange={(v) => {
                setPicked(typeof v === 'string' ? v : '')
              }}
            >
              <SelectTrigger aria-label={t('target')}>
                <SelectValue>
                  {targets.find((x) => x.id === id)?.name}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                {targets.map((x) => (
                  <SelectItem key={x.id} value={x.id}>
                    {x.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Input
              type="number"
              min={1}
              className="w-44"
              aria-label={t('keep')}
              placeholder={t('keep')}
              value={keep}
              onChange={(e) => {
                setKeep(e.target.value)
              }}
            />
            <Input
              type="number"
              min={1}
              className="w-44"
              aria-label={t('capacity')}
              placeholder={t('capacity')}
              value={capacity}
              onChange={(e) => {
                setCapacity(e.target.value)
              }}
            />
          </div>
          {forecast.error && (
            <p role="alert" className="text-destructive">
              {forecast.error.message}
            </p>
          )}
          {data && (
            <>
              <p>
                {t('now', {
                  size: formatBytes(data.bytes),
                  price: money(data.monthly_cents),
                })}
              </p>
              {data.projections.length === 0 ? (
                <p className="text-muted-foreground">
                  {t('collecting', { days: data.sample_days })}
                </p>
              ) : (
                <ul>
                  {data.projections.map((p) => (
                    <li key={p.days}>
                      {t('inDays', {
                        days: p.days,
                        size: formatBytes(p.bytes),
                        price: money(p.monthly_cents),
                      })}
                    </li>
                  ))}
                </ul>
              )}
              {data.days_until_full !== undefined && (
                <p>{t('untilFull', { days: data.days_until_full })}</p>
              )}
              {data.what_if && (
                <p>
                  {t('whatIf', {
                    keep: data.what_if.keep,
                    number: data.what_if.delete_count,
                    size: formatBytes(data.what_if.freed_bytes),
                  })}
                </p>
              )}
            </>
          )}
        </CardContent>
      )}
    </Card>
  )
}

// ref: e924bdb96e2e
