import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import type { RegistryCredential } from '../types/registryCredential'

const RegistryLoginReplacePanel = lazy(() =>
  import('./registry/RegistryLoginReplacePanel').then((m) => ({
    default: m.RegistryLoginReplacePanel,
  })),
)

export function DeleteRegistryCredentialDialog({
  credential,
}: {
  credential: RegistryCredential
}) {
  const { t } = useTranslation('common')
  const [open, setOpen] = useState(false)

  return (
    <>
      <Button
        variant="destructive"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        <TrashGlassIcon className="size-5" aria-hidden="true" />
        {t('confirmAction.registryCredential.trigger', {
          defaultValue: 'Delete',
        })}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <RegistryLoginReplacePanel
            key={credential.id}
            credential={credential}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}
