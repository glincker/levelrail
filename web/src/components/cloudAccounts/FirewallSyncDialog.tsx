import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  useProviderFirewall,
  useSyncProviderFirewall,
} from '../../queries/providerPool'
import type { ProviderMachine } from '../../types/providerPool'

// Only rules this install created are touched; the firewall id comes from the machine.
export function FirewallSyncDialog({
  accountId,
  machine,
  open,
  onOpenChange,
}: Readonly<{
  accountId: string
  machine: ProviderMachine
  open: boolean
  onOpenChange: (open: boolean) => void
}>) {
  const { t } = useTranslation('cloudAccounts')
  const fw = useProviderFirewall(accountId, machine.id, open)
  const sync = useSyncProviderFirewall(accountId, machine.id)
  const [typed, setTyped] = useState<string | null>(null)
  const firewallId = typed ?? fw.data?.firewall_id ?? ''
  const inSync = sync.data?.in_sync ?? fw.data?.in_sync

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            {t('firewall.title', { name: machine.name })}
          </DialogTitle>
          <DialogDescription>{t('firewall.description')}</DialogDescription>
        </DialogHeader>
        {fw.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{fw.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <form
          className="flex flex-wrap items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            sync.mutate(firewallId.trim())
          }}
        >
          <Field className="min-w-48 flex-1">
            <FieldLabel>{t('firewall.id')}</FieldLabel>
            <Input
              value={firewallId}
              onChange={(e) => {
                setTyped(e.target.value)
              }}
              className="font-mono"
              autoComplete="off"
            />
          </Field>
          <Button
            type="submit"
            size="sm"
            disabled={sync.isPending || firewallId.trim() === ''}
          >
            {t('firewall.sync')}
          </Button>
        </form>
        {fw.data && fw.data.firewall_id === '' ? (
          <p className="text-xs text-muted-foreground">{t('firewall.none')}</p>
        ) : null}
        {inSync !== undefined ? (
          <p role="status" className="text-sm">
            {inSync ? t('firewall.inSync') : t('firewall.drift')}
          </p>
        ) : null}
        {sync.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{sync.error.message}</AlertDescription>
          </Alert>
        ) : null}
      </DialogContent>
    </Dialog>
  )
}

// ref: 2ca459690eca
