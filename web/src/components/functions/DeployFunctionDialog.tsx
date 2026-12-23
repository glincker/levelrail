import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RocketGlassIcon } from '@thesvg/ui-react'
import { DialogTrigger } from '@/components/ui/dialog'
import { ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { PageSpinner } from '@/components/ui/page-spinner'

const DeployFlow = lazy(() =>
  import('./deploy/DeployFlow').then((m) => ({ default: m.DeployFlow })),
)

export function DeployFunctionDialog() {
  const { t } = useTranslation('functions')
  const [open, setOpen] = useState(false)
  return (
    <ModalShell
      open={open}
      onOpenChange={setOpen}
      size="md"
      trigger={
        <DialogTrigger render={<Button type="button" />}>
          <RocketGlassIcon size="1.4em" aria-hidden="true" />
          {t('deploy.open')}
        </DialogTrigger>
      }
      focusBody
    >
      <Suspense fallback={<PageSpinner />}>
        <DeployFlow
          onClose={() => {
            setOpen(false)
          }}
        />
      </Suspense>
    </ModalShell>
  )
}
