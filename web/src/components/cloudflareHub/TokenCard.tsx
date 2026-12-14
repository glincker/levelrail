import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { BrandTile } from '@/components/BrandLogoBadge'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { toast } from '@/components/ui/toast'
import { expiryState, meterSegments, METER_SEGMENTS } from '@/lib/cloudflareHub'
import {
  useDisconnectCloudflare,
  useRecheckCloudflare,
  type CloudflareCheck,
} from '../../queries/cloudflareHub'

// Brand name, not translated.
const BRAND = 'Cloudflare'

const SEGMENT_TONE = {
  ok: 'bg-success',
  soon: 'bg-amber-500',
  expired: 'bg-destructive',
  none: 'bg-success',
} as const

function ExpiryMeter({
  check,
  now,
}: Readonly<{ check: CloudflareCheck; now: number }>) {
  const { t } = useTranslation('cloudflareHub')
  const exp = expiryState(check.expires_at, now)
  const filled = meterSegments(check.not_before, check.expires_at, now)
  const label =
    exp.state === 'none'
      ? t('noExpiry')
      : exp.state === 'expired'
        ? t('expired')
        : t('expiresIn', { count: exp.daysLeft })
  return (
    <div className="grid min-w-44 gap-1.5">
      <div className="flex items-baseline justify-between gap-3 text-xs">
        <span className="text-muted-foreground">{t('lifetime')}</span>
        <span className="font-medium">{label}</span>
      </div>
      {filled === null ? null : (
        <div
          role="meter"
          aria-label={t('lifetime')}
          aria-valuemin={0}
          aria-valuemax={METER_SEGMENTS}
          aria-valuenow={filled}
          aria-valuetext={label}
          className="flex gap-0.5"
        >
          {Array.from({ length: METER_SEGMENTS }, (_, i) => (
            <span
              key={i}
              className={`h-2 flex-1 rounded-sm transition-colors duration-150 motion-reduce:transition-none ${i < filled ? SEGMENT_TONE[exp.state] : 'bg-muted'}`}
            />
          ))}
        </div>
      )}
    </div>
  )
}

export function TokenCard({
  check,
  canWrite,
  onReplace,
}: Readonly<{
  check: CloudflareCheck
  canWrite: boolean
  onReplace: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const recheck = useRecheckCloudflare()
  const disconnect = useDisconnectCloudflare()
  const [err, setErr] = useState<string | null>(null)
  // Captured once so the meter does not shift between renders.
  const [now] = useState(() => Date.now())
  const notYet = check.not_before && Date.parse(check.not_before) > now
  const local = (iso: string) => new Date(iso).toLocaleString()

  return (
    <section
      aria-label={t('title')}
      className="grid gap-4 rounded-xl bg-muted/40 p-4"
    >
      <div className="flex flex-wrap items-center gap-x-5 gap-y-3">
        <BrandTile name="cloudflare" label={BRAND} size="xl" labelled />
        <div className="min-w-44 flex-1">
          <p className="flex items-center gap-2 text-lg font-semibold">
            {check.valid ? (
              <CircleCheckGlassIcon className="size-5 text-success" />
            ) : (
              <TriangleAlertGlassIcon className="size-5 text-destructive" />
            )}
            {check.valid ? t('valid') : t('invalid')}
          </p>
          <p className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
            {check.token_type ? (
              <span>
                {t(check.token_type === 'user' ? 'typeUser' : 'typeAccount')}
              </span>
            ) : null}
            {check.account_id ? (
              <span className="font-mono">{check.account_id}</span>
            ) : null}
          </p>
        </div>
        <ExpiryMeter check={check} now={now} />
        <div className="flex gap-1.5">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={!canWrite || recheck.isPending}
            onClick={() =>
              recheck.mutate(undefined, {
                onSuccess: () =>
                  toast.add({ type: 'success', title: t('rechecked') }),
                onError: (e) => toast.add({ type: 'error', title: e.message }),
              })
            }
          >
            {recheck.isPending ? t('rechecking') : t('recheck')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={!canWrite}
            onClick={onReplace}
          >
            {t('replaceToken')}
          </Button>
          <ConfirmAction
            title={t('disconnectTitle')}
            consequences={[t('disconnectConsequence')]}
            confirmLabel={t('disconnect')}
            pendingLabel={t('disconnecting')}
            pending={disconnect.isPending}
            error={err}
            onOpenChange={() => {
              disconnect.reset()
              setErr(null)
            }}
            onConfirm={(close) =>
              disconnect.mutate(undefined, {
                onSuccess: () => {
                  toast.add({ type: 'success', title: t('disconnected') })
                  close()
                },
                onError: (e) => setErr(e.message),
              })
            }
            trigger={(open) => (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={!canWrite}
                onClick={open}
              >
                {t('disconnect')}
              </Button>
            )}
          />
        </div>
      </div>
      <p className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
        {check.expires_at ? (
          <span>
            {t('expires')}: {local(check.expires_at)}
          </span>
        ) : null}
        {check.not_before ? (
          <span className="flex items-center gap-1.5">
            {t('notBefore')}: {local(check.not_before)}
            {notYet ? <Badge variant="warning">{t('notYet')}</Badge> : null}
          </span>
        ) : null}
        <span>
          {t('checked')}: {local(check.checked_at)}
        </span>
      </p>
    </section>
  )
}

// ref: 7c029d67f6c8
