import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import { TerminalGlassIcon } from '@thesvg/ui-react'
import { ModalShell } from '@/components/ui/modal-shell'
import { setCliModalOpen } from '../../lib/cliModalStore'

const CliCommandCenter = lazy(() => import('./CliCommandCenter'))

// The body loads and fetches only while the dialog is open.
export default function CliModalDialog({ open }: { open: boolean }) {
  const { t } = useTranslation('signIn', { useSuspense: false })
  return (
    <ModalShell
      open={open}
      onOpenChange={setCliModalOpen}
      size="xl"
      logo={<TerminalGlassIcon aria-hidden="true" className="size-6" />}
      title={t('cliModal.title')}
      subtitle={t('cliModal.subtitle')}
    >
      <Suspense
        fallback={
          <p className="text-sm text-muted-foreground">
            {t('cliModal.loadingBody')}
          </p>
        }
      >
        <CliCommandCenter
          onFullPage={() => {
            setCliModalOpen(false)
          }}
        />
      </Suspense>
    </ModalShell>
  )
}

// ref: befe1c4fd86b
