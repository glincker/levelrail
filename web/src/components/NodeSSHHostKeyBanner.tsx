import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { StepUpDialog } from './env/StepUpDialog'
import { useStepUpGate } from '../hooks/useStepUpGate'
import {
  SSH_HOST_KEY_STEP_UP,
  useAcceptNodeSSHHostKey,
  useNodeSSHHostKey,
} from '../queries/nodeSSHHostKey'

// Shown only while a changed host key is parked, never auto-trusted.
export function NodeSSHHostKeyBanner({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation('nodes')
  const status = useNodeSSHHostKey(nodeId, true)
  const accept = useAcceptNodeSSHHostKey(nodeId)
  const gate = useStepUpGate((error) => {
    toast.add({
      title: error instanceof Error ? error.message : String(error),
      type: 'error',
    })
  })
  const key = status.data
  if (!key?.mismatch || !key.pending) return null
  const pending = key.pending
  return (
    <>
      <Banner
        variant="critical"
        title={t('hostKey.title')}
        action={
          <Button
            size="sm"
            variant="outline"
            disabled={accept.isPending}
            onClick={() => {
              void gate.guard(SSH_HOST_KEY_STEP_UP, async () => {
                await accept.mutateAsync(pending)
                toast.add({ title: t('hostKey.accepted'), type: 'success' })
              })
            }}
          >
            {t('hostKey.accept')}
          </Button>
        }
      >
        <p>{t('hostKey.body')}</p>
        <dl className="mt-2 grid gap-1 font-mono text-xs">
          <div className="flex flex-wrap gap-2">
            <dt>{t('hostKey.pinned')}</dt>
            <dd className="break-all">{key.pinned}</dd>
          </div>
          <div className="flex flex-wrap gap-2">
            <dt>{t('hostKey.offered')}</dt>
            <dd className="break-all">{pending}</dd>
          </div>
        </dl>
      </Banner>
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        description={t('hostKey.stepUp')}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </>
  )
}

// ref: 8cc54fcf9576
