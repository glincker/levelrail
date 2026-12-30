import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useAllowException } from '../../queries/deployCompliance'
import type { PolicyRuleId } from '../../queries/deployPolicies'
import { DAY_MS, dayOf, expiryOf } from './expiry'

const PRESET_DAYS = [7, 30, 90]

export function AllowDialog({
  app,
  rule,
  maxDays,
  onClose,
}: Readonly<{
  app: string
  rule: PolicyRuleId
  maxDays?: number
  onClose: () => void
}>) {
  const { t } = useTranslation('deployPolicies')
  const allow = useAllowException()
  const [reason, setReason] = useState('')
  const [day, setDay] = useState('')
  const [tomorrow] = useState(() => dayOf(new Date(Date.now() + DAY_MS)))
  const [last] = useState(() =>
    maxDays ? dayOf(new Date(Date.now() + maxDays * DAY_MS)) : undefined,
  )
  const valid = reason.trim() !== '' && day !== '' && (!last || day <= last)
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      focusBody
      title={t('allow.title', { app })}
      subtitle={t(`rules.${rule}.title`)}
    >
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (!valid) return
          allow.mutate(
            { app, rule, reason: reason.trim(), expires_at: expiryOf(day) },
            { onSuccess: onClose },
          )
        }}
      >
        <div className="space-y-1.5">
          <Label htmlFor="allow-reason">{t('allow.reason')}</Label>
          <Input
            id="allow-reason"
            required
            value={reason}
            onChange={(e) => {
              setReason(e.target.value)
            }}
          />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="allow-until">{t('allow.until')}</Label>
          <Input
            id="allow-until"
            type="date"
            required
            min={tomorrow}
            max={last}
            value={day}
            onChange={(e) => {
              setDay(e.target.value)
            }}
          />
          <div className="flex flex-wrap gap-1.5">
            {PRESET_DAYS.filter((n) => !maxDays || n <= maxDays).map((n) => (
              <Button
                key={n}
                type="button"
                size="xs"
                variant="outline"
                onClick={() => {
                  setDay(dayOf(new Date(Date.now() + n * DAY_MS)))
                }}
              >
                {t('allow.days', { count: n })}
              </Button>
            ))}
          </div>
        </div>
        {allow.isError ? (
          <p role="alert" className="text-sm wrap-anywhere text-destructive">
            {allow.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('fix.cancel')}
          </Button>
          <Button type="submit" disabled={!valid || allow.isPending}>
            {t('allow.submit')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: d0e348501c86
