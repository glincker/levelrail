import { useTranslation } from 'react-i18next'
import { PlugGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { formatSize } from '../lib/format'
import { useProbeBackupTarget } from '../queries/backupProbe'
import type { BackupTarget } from '../types/backupTarget'

export function BackupProbeButton({
  target,
  onPassed,
  onFailed,
}: Readonly<{
  target: BackupTarget
  onPassed: () => void
  onFailed: () => void
}>) {
  const { t } = useTranslation('settings')
  const { t: tProbe } = useTranslation('backupProbe')
  const probe = useProbeBackupTarget()
  const { can } = useAbilities()
  if (!can('write:sensitive')) return null
  const result = probe.data

  return (
    <span className="inline-flex flex-wrap items-center gap-2">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={probe.isPending}
        onClick={() => {
          probe.mutate(target.id, {
            onSuccess: () => {
              onPassed()
              toast.add({
                title: t('backupTargetsPage.table.testOk', {
                  name: target.name,
                }),
                type: 'success',
              })
            },
            onError: (error) => {
              onFailed()
              toast.add({
                title: t('backupTargetsPage.table.testFailed', {
                  name: target.name,
                }),
                description: error.message,
                type: 'error',
              })
            },
          })
        }}
      >
        <PlugGlassIcon className="size-5" aria-hidden="true" />
        {probe.isPending
          ? t('backupTargetsPage.table.testing')
          : t('backupTargetsPage.table.test')}
      </Button>
      <span role="status" className="text-xs text-muted-foreground">
        {result
          ? result.free_bytes === undefined
            ? tProbe('latency', { ms: result.latency_ms })
            : tProbe('latencyFree', {
                ms: result.latency_ms,
                free: formatSize(result.free_bytes),
              })
          : null}
      </span>
    </span>
  )
}

// ref: 5a51e4e8e868
