import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { ModalFooter, ModalHeader } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { STANDALONE_SCOPE } from '../../lib/standaloneDomain'
import { useRunGoLive } from '../../queries/goLive'
import type { StandaloneDomain } from '../../queries/standaloneDomains'
import { GoLivePanel } from '../GoLivePanel'
import { DomainDnsSetup } from '../dns/DomainDnsSetup'
import { GoLivePlanConfirm } from './GoLivePlanConfirm'
import { DomainRecords } from './ServerAddressCard'
import { StandaloneDomainForm } from './StandaloneDomainForm'

function StandaloneResult({
  saved,
  onClose,
}: {
  saved: StandaloneDomain
  onClose: () => void
}) {
  const { t } = useTranslation('domains')
  const run = useRunGoLive(STANDALONE_SCOPE, saved.domain)
  return (
    <>
      <ModalHeader>
        <DialogTitle>{t('standalone.resultTitle')}</DialogTitle>
        <DialogDescription>{t('standalone.resultBody')}</DialogDescription>
      </ModalHeader>
      <p className="font-mono text-sm break-all">
        {saved.domain}
        <span className="text-muted-foreground"> {'->'} </span>
        {saved.target_url}
      </p>
      <DomainDnsSetup
        kind="app"
        domain={saved.domain}
        fallback={<DomainRecords domain={saved.domain} />}
      />
      <GoLivePlanConfirm
        app={STANDALONE_SCOPE}
        domain={saved.domain}
        run={run}
      />
      <GoLivePanel
        app={STANDALONE_SCOPE}
        domain={saved.domain}
        initial={run.data}
      />
      <ModalFooter>
        <Button type="button" onClick={onClose}>
          {t('standalone.doneLabel')}
        </Button>
      </ModalFooter>
    </>
  )
}

// StandaloneAddBody is the "Proxy to a port or URL" side of the add dialog.
export function StandaloneAddBody({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('domains')
  const [saved, setSaved] = useState<StandaloneDomain | null>(null)

  if (saved) return <StandaloneResult saved={saved} onClose={onClose} />

  return (
    <>
      <ModalHeader>
        <DialogTitle>{t('standalone.title')}</DialogTitle>
        <DialogDescription>{t('standalone.description')}</DialogDescription>
      </ModalHeader>
      <StandaloneDomainForm
        onSaved={(d) => {
          toast.add({
            title: t('standalone.added', {
              domain: d.domain,
              target: d.target_url,
            }),
            type: 'success',
          })
          setSaved(d)
        }}
      />
    </>
  )
}
