import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import {
  usePromoteDatabaseReadCopy,
  type DatabaseCopy,
  type FenceProof,
} from '../../../queries/databaseReadCopies'
import { useRuntimeSettings } from '../../../queries/runtimeSettings'

const PROOFS: FenceProof[] = ['holder-stopped', 'holder-lost']
const EXECUTE_SETTING = 'databases.promote_execute'

export function PromoteCopyDialog({
  name,
  copy,
  server,
  onClose,
}: {
  name: string
  copy: DatabaseCopy
  server: string
  onClose: () => void
}) {
  const { t } = useTranslation('dbOverview')
  const promote = usePromoteDatabaseReadCopy(name)
  const [proof, setProof] = useState<FenceProof | null>(null)
  const settings = useRuntimeSettings([EXECUTE_SETTING])
  // An unreadable setting is not reported as off.
  const executeOff = settings.data?.settings.some(
    (s) => s.key === EXECUTE_SETTING && s.value === false,
  )

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t('copies.promoteTitle', { server })}
      subtitle={t('copies.promoteBody', { name })}
      focusBody
    >
      <div className="grid gap-4 text-sm">
        <p className="font-medium text-destructive">
          {copy.lag_seconds == null
            ? t('copies.lossUnknown')
            : t('copies.loss', { seconds: copy.lag_seconds })}
        </p>
        {executeOff ? (
          <p role="alert" className="text-destructive">
            {t('copies.executeOff', { setting: EXECUTE_SETTING })}{' '}
            <Link
              to="/settings/security-runtime"
              search={{ q: EXECUTE_SETTING }}
              className="underline"
            >
              {t('copies.executeOffLink')}
            </Link>
          </p>
        ) : null}
        <fieldset className="space-y-2">
          <legend className="font-medium">{t('copies.proofLegend')}</legend>
          {PROOFS.map((p) => (
            <label key={p} className="flex items-center gap-2">
              <input
                type="radio"
                name="fence-proof"
                checked={proof === p}
                onChange={() => {
                  setProof(p)
                }}
              />
              {t(`copies.proof.${p}`)}
            </label>
          ))}
        </fieldset>
        {promote.isError ? (
          <p role="alert" className="break-words text-destructive">
            {promote.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('copies.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            writeAction
            disabled={!proof || promote.isPending}
            onClick={() => {
              if (!proof) return
              promote.mutate(
                { nodeId: copy.node_id, proof },
                {
                  onSuccess: () => {
                    toast.add({
                      title: t('copies.promoted', { server }),
                      type: 'success',
                    })
                    onClose()
                  },
                },
              )
            }}
          >
            {promote.isPending ? t('copies.promoting') : t('copies.promote')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: da1d041c3318
