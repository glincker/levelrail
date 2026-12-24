import { Suspense, lazy, useState } from 'react'
import { UploadGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import { useAbilities } from '../../hooks/useAbilities'

const ImportProjectDialog = lazy(() => import('./ImportProjectDialog'))

// The dialog loads on the first click and unmounts on close, which drops the file and passphrase.
export function ImportProjectButton() {
  const t = useUntypedNamespaceT('projectImport')
  const { can } = useAbilities()
  const [open, setOpen] = useState(false)
  if (!can('write:sensitive')) return null
  return (
    <>
      <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
        <UploadGlassIcon size="1.4em" aria-hidden="true" />
        {t('trigger')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <ImportProjectDialog onClose={() => setOpen(false)} />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: c7c5c33ae13a
