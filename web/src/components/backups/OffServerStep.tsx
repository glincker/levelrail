import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { useAbilities } from '@/hooks/useAbilities'
import { TargetSetupForm } from './TargetSetupForm'

/** OffServerStep is the one next step when restore tests cannot run on local backups. */
export function OffServerStep({ count }: { count: number }) {
  const { t } = useTranslation('backupOffServer')
  const { can } = useAbilities()
  const [open, setOpen] = useState(false)
  return (
    <section
      aria-labelledby="off-server-title"
      className="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-lg border border-border bg-card px-4 py-3 shadow-floating"
    >
      <ShieldCheckGlassIcon size="1.4em" aria-hidden="true" />
      <div className="min-w-0 flex-1 space-y-0.5">
        <h2 id="off-server-title" className="text-sm font-medium">
          {t('offServer.title')}
        </h2>
        <p className="text-sm text-muted-foreground">
          {t('offServer.body', { count })}
        </p>
      </div>
      {can('write:sensitive') ? (
        <Button
          type="button"
          size="sm"
          className="max-sm:h-8"
          onClick={() => {
            setOpen(true)
          }}
        >
          {t('offServer.add')}
        </Button>
      ) : null}
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="md"
        title={t('offServer.add')}
        subtitle={t('offServer.subtitle')}
      >
        <TargetSetupForm
          offServerOnly
          onCreated={() => {
            setOpen(false)
          }}
        />
      </ModalShell>
    </section>
  )
}

// ref: b0f55fc8a3aa
