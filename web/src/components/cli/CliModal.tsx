import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import { TerminalGlassIcon } from '@thesvg/ui-react'
import { ModalShell } from '@/components/ui/modal-shell'
import { setCliModalOpen, useCliModalOpen } from '../../lib/cliModalStore'

const CliCommandCenter = lazy(() => import('./CliCommandCenter'))

// Mounted once in the app header so the shortcut and palette entry can open
// it even while the header badge is hidden. The body loads and fetches only
// while the dialog is open.
export function CliModal() {
  const { t } = useTranslation('signIn', { useSuspense: false })
  const open = useCliModalOpen()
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
