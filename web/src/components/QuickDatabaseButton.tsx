import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { DatabaseGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import type { AppDetail } from '../types/appDetail'

const QuickDatabaseDialog = lazy(() =>
  import('./QuickDatabaseDialog').then((m) => ({
    default: m.QuickDatabaseDialog,
  })),
)

export function QuickDatabaseButton({
  app,
  link,
}: {
  app: AppDetail
  link: 'connection' | 'attachment'
}) {
  const { t } = useTranslation('common')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        <DatabaseGlassIcon className="size-5" aria-hidden="true" />
        {t('databaseAttachment.newDatabase')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <QuickDatabaseDialog
            app={app}
            link={link}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: ebe5ca6a435a
