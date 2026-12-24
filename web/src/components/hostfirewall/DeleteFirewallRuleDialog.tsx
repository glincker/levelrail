import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { useDeleteFirewallRule } from '../../queries/firewallRules'
import type { FirewallRule } from '../../types/firewallRule'

export function DeleteFirewallRuleDialog({
  rule,
  open,
  onOpenChange,
}: {
  rule: FirewallRule
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('settings')
  const setOpen = onOpenChange
  const deleteRule = useDeleteFirewallRule()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      deleteRule.reset()
    }
  }

  return (
    <ModalShell open={open} onOpenChange={handleOpenChange} size="sm" focusBody>
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="flex items-center gap-2">
            <TriangleAlertGlassIcon
              className="size-6 text-destructive"
              aria-hidden="true"
            />
            {t('firewallRules.removeTitle')}
          </DialogTitle>
          <DialogDescription>
            {rule.action === 'allow'
              ? t('firewallRules.removeAllowBody', {
                  port: rule.port,
                  protocol: rule.protocol,
                })
              : t('firewallRules.removeDenyBody', {
                  port: rule.port,
                  protocol: rule.protocol,
                })}
          </DialogDescription>
        </ModalHeader>
        {deleteRule.isError ? <ApiErrorAlert error={deleteRule.error} /> : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              handleOpenChange(false)
            }}
          >
            {t('firewallRules.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={deleteRule.isPending}
            onClick={() => {
              deleteRule.mutate(rule.id, {
                onSuccess: () => {
                  toast.add({
                    title: t('firewallRules.removedToast'),
                    type: 'success',
                  })
                  setOpen(false)
                },
              })
            }}
          >
            {deleteRule.isPending
              ? t('firewallRules.removing')
              : t('firewallRules.remove')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
