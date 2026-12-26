import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { ModalShell } from '@/components/ui/modal-shell'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useExternalApps } from '../../queries/externalApps'
import { BringRunPanel } from '../bringRun/BringRunPanel'

const DISMISSED = 'bringExisting.dismissed.v1'

function Offer({ onDismiss }: Readonly<{ onDismiss: () => void }>) {
  const { t } = useTranslation(['bringExisting', 'liftBring'])
  const [open, setOpen] = useState(false)
  // The claimed list is a cheap read; the host is only scanned once the review opens.
  const claimed = useExternalApps()
  // Recording makes the list non-empty, which must not close an open review.
  if (!open && (!claimed.isSuccess || (claimed.data?.length ?? 0) > 0))
    return null
  return (
    <Card className="gap-3 p-4 text-sm">
      <div>
        <h2 className="text-base font-semibold">{t('title')}</h2>
        <p className="text-muted-foreground">{t('body')}</p>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button
          size="sm"
          onClick={() => {
            setOpen(true)
          }}
        >
          {t('liftBring:review')}
        </Button>
        <Button
          size="sm"
          variant="outline"
          render={<Link to="/migrate" />}
          nativeButton={false}
          onClick={onDismiss}
        >
          {t('find')}
        </Button>
        <Button size="sm" variant="ghost" onClick={onDismiss}>
          {t('dismiss')}
        </Button>
      </div>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        title={t('liftBring:review')}
      >
        {open ? <BringRunPanel /> : null}
      </ModalShell>
    </Card>
  )
}

/** Offers root a look at what the server already runs, until answered once. */
export function BringExistingCard() {
  const isRoot = useIsRoot()
  const [dismissed, setDismissed] = useState(
    () => window.localStorage.getItem(DISMISSED) === '1',
  )
  if (!isRoot || dismissed) return null
  return (
    <Offer
      onDismiss={() => {
        window.localStorage.setItem(DISMISSED, '1')
        setDismissed(true)
      }}
    />
  )
}

// ref: f377ce89d1f3
