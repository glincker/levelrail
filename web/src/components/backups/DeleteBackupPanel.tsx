import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { RoleGate } from '@/components/ui/RoleGate'
import { formatRelativeTime } from '../../lib/relativeTime'
import type { DeleteBackupGate } from './useDeleteBackupGate'

/** DeleteBackupPanel shows the last good backup and takes a new one from inside a delete dialog. */
export function DeleteBackupPanel({ gate }: { gate: DeleteBackupGate }) {
  const { t } = useTranslation('backups')
  const waiveId = useId()
  if (!gate.visible) return null
  return (
    <div className="space-y-2 rounded-md border border-border p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-xs text-muted-foreground">
          {gate.lastBackupAt
            ? t('deleteData.lastBackup', {
                when: formatRelativeTime(gate.lastBackupAt),
              })
            : t('deleteData.noBackup')}
        </p>
        {gate.hasTarget ? (
          <RoleGate ability="write:sensitive">
            <Button
              type="button"
              variant="outline"
              size="sm"
              writeAction
              disabled={gate.status === 'running'}
              onClick={() => {
                void gate.run()
              }}
            >
              {t('deleteData.backupNow')}
            </Button>
          </RoleGate>
        ) : null}
      </div>
      <p role="status" className="text-xs text-muted-foreground empty:hidden">
        {gate.status === 'running' ? t('deleteData.running') : null}
        {gate.status === 'succeeded' ? t('deleteData.succeeded') : null}
      </p>
      {gate.status === 'failed' ? (
        <>
          <Alert variant="destructive">
            <AlertDescription>
              {t('deleteData.failed')} {gate.failure}
            </AlertDescription>
          </Alert>
          <div className="flex items-start gap-2">
            <Checkbox
              id={waiveId}
              checked={gate.waived}
              onCheckedChange={(next) => {
                gate.setWaived(next === true)
              }}
              className="mt-0.5"
            />
            <Label htmlFor={waiveId}>{t('deleteData.waive')}</Label>
          </div>
        </>
      ) : null}
    </div>
  )
}
