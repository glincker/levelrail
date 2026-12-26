import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '../../hooks/useAbilities'
import { ApiError } from '../../lib/apiError'
import {
  useApplyDefaultEnvBackfill,
  useDefaultEnvBackfillPreview,
} from '../../queries/projects'

/** Offers a default environment to every project that has none. */
export function DefaultEnvBackfill() {
  const { t } = useTranslation('projectSetup')
  const { can } = useAbilities()
  const allowed = can('write')
  const preview = useDefaultEnvBackfillPreview(allowed)
  const apply = useApplyDefaultEnvBackfill()
  const [open, setOpen] = useState(false)
  const missing = preview.data?.projects ?? []
  if (!allowed) return null
  if (apply.data) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('backfill.done', { count: apply.data.applied })}
      </p>
    )
  }
  if (preview.error) {
    // 403 is a team-scoped caller, 501 a store without default environments.
    const status =
      preview.error instanceof ApiError ? preview.error.status : undefined
    if (status === 403 || status === 501) return null
    return (
      <p role="alert" className="text-sm text-destructive">
        {preview.error.message}
      </p>
    )
  }
  if (missing.length === 0) return null
  const name = preview.data?.environment_name ?? ''
  return (
    <Card className="flex flex-wrap items-center justify-between gap-3 p-4">
      <p className="text-sm">
        {t('backfill.missing', { count: missing.length, name })}
      </p>
      <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
        {t('backfill.action')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('backfill.action')}
        description={t('backfill.missing', { count: missing.length, name })}
        consequences={[missing.map((p) => p.name).join(', ')]}
        confirmLabel={t('backfill.action')}
        pending={apply.isPending}
        error={apply.error?.message}
        onConfirm={() => apply.mutate()}
      />
    </Card>
  )
}

// ref: 8b10f827fd87
