import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import { downloadText } from '../../lib/sqlConsole/export'
import { useAdoptExport } from '../../queries/adoptExport'

export function MoveBackDialog({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('adoptExport')
  const [open, setOpen] = useState(false)
  const files = useAdoptExport(app, open)
  return (
    <>
      <Button
        size="sm"
        variant="outline"
        className="ms-auto"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="lg"
        title={t('title', { app })}
        subtitle={t('subtitle')}
      >
        {files.isPending ? (
          <Skeleton className="h-40 w-full rounded-lg" />
        ) : null}
        {files.isError ? (
          <Banner variant="critical" title={t('loadError')}>
            {files.error.message}
          </Banner>
        ) : null}
        <div className="space-y-4">
          {files.data?.map((f) => (
            <section key={f.name} className="space-y-1">
              <div className="flex items-center justify-between gap-2">
                <h4 className="font-medium break-all">{f.name}</h4>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    downloadText(f.name, 'text/plain', f.content)
                  }}
                >
                  {t('download')}
                </Button>
              </div>
              <pre className="bg-muted max-h-64 overflow-auto rounded-md p-3 text-xs">
                {f.content}
              </pre>
            </section>
          ))}
        </div>
      </ModalShell>
    </>
  )
}

// ref: 09df49428edc
