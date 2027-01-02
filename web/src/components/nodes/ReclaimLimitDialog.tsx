import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { formatSize } from '@/lib/format'
import { appDetailQueryOptions } from '../../queries/apps'
import {
  DEFAULT_MARGIN_PERCENT,
  MAX_MARGIN_PERCENT,
  newLimitBytes,
  useReclaimLimit,
  type ReclaimLimitResult,
} from '../../queries/reclaimableMemory'

export interface ReclaimLimitTarget {
  app: string
  mode: 'apply' | 'revert'
  memoryBytes: number
}

export function ReclaimLimitDialog({
  target,
  onClose,
  onDone,
}: {
  target: ReclaimLimitTarget
  onClose: () => void
  onDone: (result: ReclaimLimitResult) => void
}) {
  const { t } = useTranslation('reclaimableMemory')
  const { app, mode, memoryBytes } = target
  const apply = mode === 'apply'
  const detail = useQuery(appDetailQueryOptions(app))
  const change = useReclaimLimit(app)
  const [margin, setMargin] = useState(String(DEFAULT_MARGIN_PERCENT))
  const marginId = useId()
  const marginValue = Number(margin)
  const marginValid =
    margin !== '' &&
    Number.isInteger(marginValue) &&
    marginValue >= 0 &&
    marginValue <= MAX_MARGIN_PERCENT
  const limit = detail.data?.resources?.memory_bytes

  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      title={t(apply ? 'applyTitle' : 'revertTitle', { app })}
      description={t(apply ? 'applyDescription' : 'revertDescription')}
      confirmLabel={t(apply ? 'apply' : 'revert')}
      pendingLabel={t('saving')}
      pending={change.isPending}
      confirmDisabled={!detail.data || (apply && !marginValid)}
      error={(change.error ?? detail.error)?.message ?? null}
      onConfirm={() => {
        change.mutate(apply ? marginValue : null, {
          onSuccess: (result) => {
            onDone(result)
            onClose()
          },
        })
      }}
    >
      {detail.data ? (
        <div className="space-y-1 text-sm tabular-nums">
          <p>
            {t('currentLimit', {
              value: limit ? formatSize(limit) : t('noLimit'),
            })}
          </p>
          {apply && marginValid ? (
            <p className="font-medium">
              {t('newLimit', {
                value: formatSize(newLimitBytes(memoryBytes, marginValue)),
              })}
            </p>
          ) : null}
        </div>
      ) : null}
      {apply ? (
        <div className="space-y-1.5">
          <Label htmlFor={marginId}>{t('margin')}</Label>
          <Input
            id={marginId}
            type="number"
            min={0}
            max={MAX_MARGIN_PERCENT}
            value={margin}
            aria-invalid={!marginValid}
            onChange={(event) => {
              setMargin(event.target.value)
            }}
          />
        </div>
      ) : null}
    </ConfirmDialog>
  )
}

// ref: 9e494055f202
