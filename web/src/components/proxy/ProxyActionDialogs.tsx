// The "add a route" dialog behind the map's ghost slots, loaded on demand.
import { useTranslation } from 'react-i18next'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { StandaloneDomainForm } from '../domains/StandaloneDomainForm'
import type { TargetMode } from '@/lib/standaloneDomain'
import type { RouteRow } from './proxyModel'

export default function ProxyActionDialogs({
  onClose,
  initialMode,
}: {
  dialog: 'route'
  rows: RouteRow[]
  onClose: () => void
  initialMode?: TargetMode
}) {
  const { t } = useTranslation('proxyPage')
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('actions.route.title')}</DialogTitle>
          <DialogDescription>{t('dialog.route')}</DialogDescription>
        </ModalHeader>
        <StandaloneDomainForm
          initialMode={initialMode}
          onSaved={(d) => {
            toast.add({
              title: t('dialog.added', { domain: d.domain }),
              type: 'success',
            })
            onClose()
          }}
        />
      </div>
    </ModalShell>
  )
}

// ref: be851e62b71b
