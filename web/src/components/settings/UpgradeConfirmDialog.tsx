import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '../ui/button'
import { Checkbox } from '../ui/checkbox'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import type { SelfUpgradePlan } from '../../queries/selfUpgrade'

export function UpgradeConfirmDialog({
  open,
  onOpenChange,
  plan,
  pending,
  error,
  onConfirm,
  notice,
  confirmLabel,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  plan: SelfUpgradePlan
  pending: boolean
  error?: string
  onConfirm: (ack: string[]) => void
  notice?: ReactNode
  confirmLabel?: string
}) {
  const { t } = useTranslation('updates')
  const [acked, setAcked] = useState<Record<string, boolean>>({})
  const needAck = plan.breaking.filter((b) => b.requires_ack)
  const allAcked = needAck.every((b) => acked[b.id])

  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="md"
      title={t('upgradeNow.confirmTitle', { version: plan.target_version })}
      subtitle={t('upgradeNow.confirmDescription', {
        current: plan.current_version,
        target: plan.target_version,
      })}
      focusBody
    >
      <div className="grid gap-4">
        <div className="space-y-4 text-sm">
          {notice}
          {plan.breaking.length > 0 ? (
            <div className="space-y-2">
              <p className="font-medium">{t('selfUpgrade.breakingTitle')}</p>
              <ul className="space-y-2">
                {plan.breaking.map((b) => (
                  <li
                    key={b.id}
                    className="flex items-start gap-2 rounded-md bg-muted px-3 py-2"
                  >
                    {b.requires_ack ? (
                      <Checkbox
                        id={`ack-${b.id}`}
                        checked={acked[b.id] === true}
                        onCheckedChange={(v) =>
                          setAcked((prev) => ({ ...prev, [b.id]: v === true }))
                        }
                      />
                    ) : null}
                    <label htmlFor={`ack-${b.id}`} className="min-w-0 flex-1">
                      <span className="font-mono text-xs text-muted-foreground">
                        {b.version}
                      </span>{' '}
                      {b.summary}
                    </label>
                  </li>
                ))}
              </ul>
            </div>
          ) : (
            <p className="text-muted-foreground">
              {t('selfUpgrade.noBreaking')}
            </p>
          )}
          <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
            <li>{t('upgradeNow.willBackup')}</li>
            <li>{t('upgradeNow.willRestart')}</li>
            <li>{t('upgradeNow.willRollback')}</li>
          </ul>
          {error ? (
            <p role="alert" className="text-destructive">
              {error}
            </p>
          ) : null}
        </div>
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => onOpenChange(false)}
          >
            {t('schedule.cancel')}
          </Button>
          <Button
            type="button"
            disabled={pending || !allAcked}
            onClick={() =>
              onConfirm(needAck.filter((b) => acked[b.id]).map((b) => b.id))
            }
          >
            {pending
              ? t('selfUpgrade.starting')
              : (confirmLabel ?? t('upgradeNow.confirm'))}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
