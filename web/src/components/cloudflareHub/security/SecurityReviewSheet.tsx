import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  useApplySecurity,
  type SecurityPatch,
  type SecurityPlan,
} from '../../../queries/cloudflareSecurity'
import { fieldHead, formatValue, securityErrorMessage } from './securityModel'

export function SecurityReviewSheet({
  zoneId,
  zoneName,
  patch,
  plan,
  onClose,
  onApplied,
}: Readonly<{
  zoneId: string
  zoneName: string
  patch: SecurityPatch
  plan: SecurityPlan
  onClose: () => void
  onApplied: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [force, setForce] = useState(false)
  const missing = plan.missing ?? []
  const apply = useApplySecurity(zoneId)
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(securityErrorMessage(e, t)),
  )
  const run = async () => {
    setError('')
    setBusy(true)
    try {
      // Step-up opens before the real call whenever the dry run asks for it.
      await stepUp.settle(
        async () => {
          await apply.mutateAsync(force ? { ...patch, force } : patch)
          toast.add({ type: 'success', title: t('security.applied') })
          onApplied()
        },
        plan.step_up.required ? plan.step_up.reason : undefined,
        plan.step_up.required,
      )
    } finally {
      setBusy(false)
    }
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-lg">
        <SheetHeader>
          <SheetTitle>{t('security.reviewTitle')}</SheetTitle>
          <SheetDescription>
            {t('security.reviewDesc', { zone: zoneName })}
          </SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">
          {plan.critical ? (
            <Badge variant="warning" className="w-fit">
              {t('security.critical')}
            </Badge>
          ) : null}
          <ul aria-label={t('security.changes')} className="grid gap-1.5">
            {plan.diff.map((row) => (
              <li
                key={row.field}
                className="grid gap-0.5 rounded-lg bg-muted/40 px-3 py-2 text-sm"
              >
                <span className="flex flex-wrap items-center gap-2">
                  <span className="font-medium">
                    {t(`security.field.${fieldHead(row.field)}`, {
                      defaultValue: row.field,
                    })}
                  </span>
                  <span
                    className={
                      row.weakens ? 'text-tone-warning' : 'text-foreground'
                    }
                  >
                    <span className="text-muted-foreground line-through">
                      {formatValue(row.field, row.from, t)}
                    </span>{' '}
                    {formatValue(row.field, row.to, t)}
                  </span>
                  {row.weakens ? (
                    <Badge variant="warning">{t('security.weakens')}</Badge>
                  ) : null}
                </span>
                {row.weakens ? (
                  <span className="text-xs text-tone-warning">
                    {t(`security.why.${fieldHead(row.field)}`, {
                      defaultValue: t('security.whyDefault'),
                    })}
                  </span>
                ) : null}
              </li>
            ))}
          </ul>
          {missing.length > 0 ? (
            <div className="grid gap-1.5">
              <p className="text-sm font-medium">{t('certs.ssl.missing')}</p>
              <ul className="grid gap-0.5 font-mono text-xs">
                {missing.map((h) => (
                  <li key={h}>{h}</li>
                ))}
              </ul>
              <label className="flex items-center gap-2 text-sm">
                <Switch checked={force} onCheckedChange={setForce} />
                {t('certs.ssl.force')}
              </label>
            </div>
          ) : null}
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
        </div>
        <SheetFooter className="flex-row justify-end">
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('security.cancel')}
          </Button>
          <Button
            type="button"
            variant={plan.critical ? 'destructive' : 'default'}
            disabled={busy || (missing.length > 0 && !force)}
            onClick={() => void run()}
          >
            {t('security.apply')}
          </Button>
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: a1d43605a8f2
