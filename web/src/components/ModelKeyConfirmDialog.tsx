import { useState } from 'react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { DEFAULT_GRACE_SECONDS, GRACE_PRESETS } from '../lib/modelKeyForm'
import type { ModelKey } from '../types/models'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'

export type KeyAction = 'rotate' | 'revoke'

// Confirms a rotate (with a grace window for the old key) or a revoke.
export function ModelKeyConfirmDialog({
  action,
  target,
  pending,
  onConfirm,
  onClose,
}: {
  action: KeyAction
  target: ModelKey
  pending: boolean
  onConfirm: (graceSeconds?: number) => void
  onClose: () => void
}) {
  const [grace, setGrace] = useState(DEFAULT_GRACE_SECONDS)
  const rotating = action === 'rotate'
  const t = useUntypedNamespaceT('models')
  return (
    <ModalShell
      open={true}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="sm"
      title={t(
        rotating ? 'keyDialog.rotateHeading' : 'keyDialog.revokeHeading',
        { name: target.name },
      )}
      subtitle={t(rotating ? 'keyDialog.rotateText' : 'keyDialog.revokeText')}
      focusBody
    >
      <div className="grid gap-4">
        {rotating ? (
          <div className="space-y-1.5">
            <p className="text-xs text-muted-foreground">
              {t('keyDialog.keepOld')}
            </p>
            <div className="flex flex-wrap gap-1.5">
              {GRACE_PRESETS.map((p) => (
                <Button
                  key={p.id}
                  type="button"
                  size="xs"
                  variant={grace === p.seconds ? 'default' : 'outline'}
                  onClick={() => {
                    setGrace(p.seconds)
                  }}
                >
                  {t(`keyDialog.grace.${p.id}`)}
                </Button>
              ))}
            </div>
          </div>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('keyDialog.cancel')}
          </Button>
          <Button
            type="button"
            variant={rotating ? 'default' : 'destructive'}
            disabled={pending}
            onClick={() => {
              onConfirm(rotating ? grace : undefined)
            }}
          >
            {t(rotating ? 'keyDialog.rotate' : 'keyDialog.revoke')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
