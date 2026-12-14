import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { formatDate } from '../../lib/format'
import {
  minExpiryDate,
  secretExpiryState,
  type SecretExpiryState,
} from '../../lib/secretExpiry'
import { useSetSecretExpiry } from '../../queries/secretExpiry'

const VARIANT = {
  none: 'muted',
  expired: 'destructive',
  soon: 'warning',
  ok: 'success',
} as const satisfies Record<SecretExpiryState, string>

// Inline expiry for one secret: a coloured date badge, a date picker and a clear button.
export function SecretExpiryControl({
  appName,
  secretKey,
  expiresAt,
  warnDays,
  canEdit,
}: Readonly<{
  appName: string
  secretKey: string
  expiresAt?: string
  warnDays?: number
  canEdit: boolean
}>) {
  const { t } = useTranslation('secretRotation')
  const save = useSetSecretExpiry(appName)
  const [date, setDate] = useState('')
  const [now] = useState(() => Date.now())
  const state = secretExpiryState(expiresAt, warnDays, now)

  const submit = (value: string) => {
    save.mutate(
      { key: secretKey, expiresAt: value },
      {
        onSuccess: () => {
          setDate('')
          toast.add({
            title: t(value === '' ? 'expiry.cleared' : 'expiry.saved', {
              key: secretKey,
            }),
            type: 'success',
          })
        },
        onError: (e) => {
          toast.add({ title: e.message, type: 'error' })
        },
      },
    )
  }

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Badge variant={VARIANT[state]}>
        {state === 'none'
          ? t('expiry.none')
          : t(`expiry.state.${state}`, {
              date: formatDate(expiresAt, t('unknownDate')),
            })}
      </Badge>
      {canEdit ? (
        <>
          <Input
            type="date"
            className="h-8 w-36"
            aria-label={t('expiry.pickLabel', { key: secretKey })}
            min={minExpiryDate(now)}
            value={date}
            onChange={(e) => {
              setDate(e.target.value)
            }}
          />
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={date === '' || save.isPending}
            onClick={() => {
              submit(date)
            }}
          >
            {t('expiry.set')}
          </Button>
          {expiresAt ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={save.isPending}
              onClick={() => {
                submit('')
              }}
            >
              {t('expiry.clear')}
            </Button>
          ) : null}
        </>
      ) : null}
    </div>
  )
}

// ref: ca9718a2b904
