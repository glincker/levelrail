import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { LoadError } from '@/components/LoadError'
import { toast } from '@/components/ui/toast'
import { formatAbsolute } from '@/lib/dateFormat'
import {
  useAddScanException,
  useDownloadScanVex,
  useRemoveScanException,
  useScanExceptions,
} from '../queries/supplyChainExceptions'

const DAY_MS = 86_400_000

function envDays(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isInteger(n) && n > 0 ? n : fallback
}

// Starting expiry; the server cap (supply_chain.exception_max_days) still wins.
const DEFAULT_DAYS = envDays(
  import.meta.env.VITE_SCAN_EXCEPTION_DEFAULT_DAYS,
  30,
)

// SupplyChainExceptionsPanel lists, adds and removes per-app CVE exceptions.
// Every exception needs an owner, a reason and an expiry within the server cap.
export function SupplyChainExceptionsPanel({ appName }: { appName: string }) {
  const { t } = useTranslation('security')
  const list = useScanExceptions(appName, true)
  const add = useAddScanException(appName)
  const remove = useRemoveScanException(appName)
  const vex = useDownloadScanVex(appName)
  const [vulnId, setVulnId] = useState('')
  const [owner, setOwner] = useState('')
  const [reason, setReason] = useState('')
  const [days, setDays] = useState<string | null>(null)

  if (list.isError) {
    return (
      <LoadError
        title={t('exceptions.title')}
        error={list.error}
        onRetry={() => void list.refetch()}
      />
    )
  }
  const maxDays = list.data?.max_days ?? DEFAULT_DAYS
  const daysText = days ?? String(Math.min(DEFAULT_DAYS, maxDays))
  const n = Number(daysText)
  const daysOk = Number.isInteger(n) && n >= 1 && n <= maxDays
  const canSubmit =
    daysOk &&
    vulnId.trim() !== '' &&
    owner.trim() !== '' &&
    reason.trim() !== '' &&
    !add.isPending

  function submit(e: FormEvent) {
    e.preventDefault()
    if (!canSubmit) return
    add.mutate(
      {
        vuln_id: vulnId.trim(),
        owner: owner.trim(),
        reason: reason.trim(),
        expires_at: new Date(Date.now() + n * DAY_MS).toISOString(),
      },
      {
        onSuccess: () => {
          setVulnId('')
          setReason('')
          toast.add({ title: t('exceptions.added'), type: 'success' })
        },
        onError: (error) =>
          toast.add({
            title: t('exceptions.addError'),
            description: error.message,
            type: 'error',
          }),
      },
    )
  }

  function drop(id: string) {
    remove.mutate(id, {
      onError: (error) =>
        toast.add({
          title: t('exceptions.removeError'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  function downloadVex() {
    vex.mutate(undefined, {
      onError: (error) =>
        toast.add({
          title: t('exceptions.vexError'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  return (
    <section
      aria-labelledby="scan-exceptions-title"
      className="space-y-3 rounded-md border border-border p-3"
    >
      <div>
        <h3 id="scan-exceptions-title" className="text-sm font-medium">
          {t('exceptions.title')}
        </h3>
        <p className="text-xs text-muted-foreground">
          {t('exceptions.hint', { max: maxDays })}
        </p>
      </div>

      {list.isPending ? (
        <p className="text-sm text-muted-foreground">
          {t('exceptions.loading')}
        </p>
      ) : list.data.exceptions.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('exceptions.empty')}</p>
      ) : (
        <ul className="divide-y divide-border rounded-md border border-border">
          {list.data.exceptions.map((e) => (
            <li
              key={e.id}
              className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2 text-sm"
            >
              <span className="font-mono text-xs">{e.vuln_id}</span>
              {e.expired ? (
                <Badge variant="destructive">{t('exceptions.expired')}</Badge>
              ) : (
                <Badge variant="muted">{t('exceptions.active')}</Badge>
              )}
              <span className="min-w-0 flex-1 truncate text-muted-foreground">
                {e.owner}: {e.reason}
              </span>
              <span className="text-xs text-muted-foreground">
                {t(e.expired ? 'exceptions.expiredOn' : 'exceptions.until', {
                  date: formatAbsolute(e.expires_at),
                })}
              </span>
              <Button
                size="sm"
                variant="outline"
                disabled={remove.isPending}
                aria-label={t('exceptions.removeLabel', { id: e.vuln_id })}
                onClick={() => drop(e.id)}
              >
                {t('exceptions.remove')}
              </Button>
            </li>
          ))}
        </ul>
      )}

      {list.data && list.data.exceptions.length > 0 ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={vex.isPending}
          onClick={downloadVex}
        >
          {t('exceptions.downloadVex')}
        </Button>
      ) : null}

      <form
        onSubmit={submit}
        className="flex flex-wrap items-end gap-2"
        aria-label={t('exceptions.formLabel')}
      >
        <div className="space-y-1">
          <Label htmlFor="scan-exc-vuln">{t('exceptions.vulnId')}</Label>
          <Input
            id="scan-exc-vuln"
            className="w-44"
            value={vulnId}
            placeholder={t('exceptions.vulnIdExample')}
            onChange={(e) => setVulnId(e.target.value)}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="scan-exc-owner">{t('exceptions.owner')}</Label>
          <Input
            id="scan-exc-owner"
            className="w-32"
            value={owner}
            onChange={(e) => setOwner(e.target.value)}
          />
        </div>
        <div className="min-w-40 flex-1 space-y-1">
          <Label htmlFor="scan-exc-reason">{t('exceptions.reason')}</Label>
          <Input
            id="scan-exc-reason"
            value={reason}
            onChange={(e) => setReason(e.target.value)}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="scan-exc-days">{t('exceptions.days')}</Label>
          <Input
            id="scan-exc-days"
            type="number"
            inputMode="numeric"
            min={1}
            max={maxDays}
            className="w-20"
            value={daysText}
            aria-invalid={!daysOk}
            onChange={(e) => setDays(e.target.value)}
          />
        </div>
        <Button type="submit" size="sm" disabled={!canSubmit}>
          {t('exceptions.add')}
        </Button>
        {!daysOk && (
          <p role="alert" className="basis-full text-xs text-destructive">
            {t('exceptions.daysInvalid', { max: maxDays })}
          </p>
        )}
      </form>
    </section>
  )
}
