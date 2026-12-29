import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useRuntimeSettings } from '../queries/runtimeSettings'
import { TrashGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { usePurgeAuditLog } from '../queries/auditLog'

// Manual, on-demand counterpart to the control plane's own automatic
// retention sweep (internal/api/audit_retention.go's RunAuditLogSweeper):
// for an operator who wants entries past the retention window cleared
// right now rather than waiting for the next tick. Mirrors
// DeleteNodeDialog's confirm-dialog shape: destructive, so a bare
// one-click button isn't enough, but it never deletes more than the
// server's own configured retention window already allows, so the copy
// says exactly that rather than implying a full wipe.
export function PurgeAuditLogDialog() {
  const [open, setOpen] = useState(false)
  const purgeAuditLog = usePurgeAuditLog()
  const { t } = useTranslation('controlPlaneReplica')
  // The live setting, so the warning states the real cut-off.
  const { data } = useRuntimeSettings(['retention.audit_log_days'])
  const days = Number(
    data?.settings.find((s) => s.key === 'retention.audit_log_days')?.value,
  )

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      purgeAuditLog.reset()
    }
  }

  return (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <TrashGlassIcon className="size-5" aria-hidden="true" />
        {t('purge.button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={
          <span className="flex items-center gap-1.5 text-destructive">
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            {t('purge.title')}
          </span>
        }
        subtitle={
          days > 0 ? t('purge.body', { count: days }) : t('purge.bodyUnknown')
        }
        focusBody
      >
        <div className="grid gap-4">
          {purgeAuditLog.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {purgeAuditLog.error.message}
            </p>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              {t('purge.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={purgeAuditLog.isPending}
              onClick={() => {
                purgeAuditLog.mutate(undefined, {
                  onSuccess: (result) => {
                    setOpen(false)
                    toast.add({
                      title: t('purge.purged', { count: result.deleted }),
                      type: 'success',
                    })
                  },
                })
              }}
            >
              {purgeAuditLog.isPending
                ? t('purge.purging')
                : t('purge.confirm')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
