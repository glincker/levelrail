import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { useImportLoadBalancer } from '../../queries/loadBalancerImport'

export function LbImportDialog({
  appName,
  open,
  onOpenChange,
}: {
  appName: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('statePlaceholders')
  const run = useImportLoadBalancer(appName)
  const [yaml, setYaml] = useState('')
  const [service, setService] = useState('')

  const close = (next: boolean) => {
    if (!next) run.reset()
    onOpenChange(next)
  }

  const submit = () => {
    run.mutate(
      { yaml, service: service.trim() },
      {
        onSuccess: () => {
          toast.add({ title: t('lb.import.done'), type: 'success' })
          setYaml('')
          close(false)
        },
      },
    )
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={close}
      size="lg"
      keepOpenOnOutsidePress={yaml !== '' || service !== ''}
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('lb.import.title')}</DialogTitle>
          <DialogDescription>{t('lb.import.description')}</DialogDescription>
        </ModalHeader>
        <label className="grid gap-1 text-sm">
          {t('lb.import.yaml')}
          <textarea
            value={yaml}
            onChange={(e) => {
              setYaml(e.target.value)
            }}
            rows={12}
            spellCheck={false}
            className="rounded-md border border-border bg-background p-2 font-mono text-xs"
          />
        </label>
        <label className="grid gap-1 text-sm">
          {t('lb.import.service', { app: appName })}
          <Input
            value={service}
            onChange={(e) => {
              setService(e.target.value)
            }}
          />
        </label>
        {run.error ? (
          <Alert variant="destructive">
            <AlertDescription>{run.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              close(false)
            }}
          >
            {t('lb.import.cancel')}
          </Button>
          <Button
            type="button"
            disabled={yaml.trim() === '' || run.isPending}
            onClick={submit}
          >
            {run.isPending ? t('lb.import.submitting') : t('lb.import.submit')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: 13e9e00961b4
