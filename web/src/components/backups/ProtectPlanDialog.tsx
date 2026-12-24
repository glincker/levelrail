import { NativeSelect } from '@/components/ui/native-select'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { useBackupCoverage } from '../../queries/backupCoverage'
import { useApplyProtect, useProtectPlan } from '../../queries/backupReadiness'
import { TruncatedText } from '@/components/ui/TruncatedText'

function resourceLabel(r: { app_name?: string; name?: string }): string {
  return r.app_name ? `${r.app_name}/${r.name ?? ''}` : (r.name ?? '')
}

/** ProtectPlanDialog previews what would fix the resources that are not ready, then applies it. */
export function ProtectPlanDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('backups')
  const [targetId, setTargetId] = useState('')
  const targets = useBackupCoverage().data?.targets ?? []
  const apply = useApplyProtect()
  const plan = useProtectPlan(targetId, !apply.data)
  const report = apply.data ?? plan.data
  const error = apply.error ?? plan.error
  const actionable = report?.items.some((i) => i.status === 'planned') ?? false

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('readiness.protect.title')}</DialogTitle>
          <DialogDescription>
            {t('readiness.protect.description')}
          </DialogDescription>
        </ModalHeader>
        {targets.length > 1 && !apply.data ? (
          <div className="space-y-1">
            <Label htmlFor="protect-target">
              {t('readiness.protect.target')}
            </Label>
            <NativeSelect
              id="protect-target"
              className="w-full"
              value={targetId || (report?.target?.id ?? '')}
              onChange={(e) => {
                setTargetId(e.target.value)
              }}
            >
              <option value="">{t('readiness.protect.chooseTarget')}</option>
              {targets.map((target) => (
                <option key={target.id} value={target.id}>
                  {target.name}
                </option>
              ))}
            </NativeSelect>
          </div>
        ) : null}
        {error ? (
          <p role="alert" className="text-sm text-destructive">
            {error.message}
          </p>
        ) : null}
        {!report && !error ? <Skeleton className="h-24 w-full" /> : null}
        {report ? (
          <div className="space-y-3" aria-live="polite">
            {report.items.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t('readiness.protect.nothing')}
              </p>
            ) : (
              <ul className="divide-y divide-border">
                {report.items.map((item) => (
                  <li
                    key={`${item.action}/${item.kind}/${resourceLabel(item)}`}
                    className="flex flex-wrap items-baseline gap-x-3 py-2 text-sm"
                  >
                    <TruncatedText
                      as="span"
                      text={resourceLabel(item)}
                      className="min-w-0 truncate font-medium"
                    />
                    <span>{t(`readiness.protect.action.${item.action}`)}</span>
                    <span className="ml-auto text-xs">
                      {t(`readiness.protect.status.${item.status}`)}
                    </span>
                    {item.reason ? (
                      <span className="basis-full text-xs text-muted-foreground">
                        {item.reason}
                      </span>
                    ) : null}
                  </li>
                ))}
              </ul>
            )}
            {report.gaps.length > 0 ? (
              <div className="space-y-1">
                <h3 className="text-sm font-medium">
                  {t('readiness.protect.gaps')}
                </h3>
                <ul className="space-y-1 text-xs text-muted-foreground">
                  {report.gaps.map((gap) => (
                    <li key={`${gap.code}/${gap.kind}/${resourceLabel(gap)}`}>
                      {gap.name ? `${resourceLabel(gap)}: ` : ''}
                      {t(`readiness.reason.${gap.code}`, {
                        defaultValue: gap.text,
                      })}
                    </li>
                  ))}
                </ul>
              </div>
            ) : null}
          </div>
        ) : null}
        <ModalFooter>
          <Button variant="ghost" onClick={onClose}>
            {t('readiness.protect.close')}
          </Button>
          {apply.data ? null : (
            <Button
              disabled={!actionable || apply.isPending}
              onClick={() => {
                apply.mutate(targetId)
              }}
            >
              {t('readiness.protect.apply')}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: d5ff1641badf
