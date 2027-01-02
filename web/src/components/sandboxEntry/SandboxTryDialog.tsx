import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ModalShell } from '@/components/ui/modal-shell'
import { SandboxRunner } from '../sandbox/SandboxRunner'

export default function SandboxTryDialog({
  command,
  onClose,
}: {
  command: string
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('sandboxEntry')
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      keepOpenOnOutsidePress
      title={t('title')}
      subtitle={t('note')}
    >
      {/* Portal events still bubble in React: keep the host form from submitting. */}
      <div
        onSubmit={(e) => {
          e.stopPropagation()
        }}
      >
        <SandboxRunner defaultCommand={command} />
      </div>
    </ModalShell>
  )
}

// ref: e10617ca3753
