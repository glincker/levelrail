import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import {
  useCreateTunnel,
  type Tunnel,
  type TunnelRun,
} from '../../../queries/cloudflareTunnels'

const DEFAULT_PREFIX = 'levelrail'

// This host's first label makes the name recognisable in the Cloudflare dashboard.
function defaultName(): string {
  const host = window.location.hostname.split('.')[0] ?? ''
  const label = host.replace(/[^a-z0-9-]/gi, '').toLowerCase()
  return label && label !== 'localhost'
    ? `${DEFAULT_PREFIX}-${label}`
    : DEFAULT_PREFIX
}

export function CreateSheet({
  onCreated,
  onClose,
}: Readonly<{
  onCreated: (tunnel: Tunnel, run: TunnelRun) => void
  onClose: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const create = useCreateTunnel()
  const [name, setName] = useState(defaultName)
  const [error, setError] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setError('')
    const clean = name.trim()
    if (!clean) return
    create.mutate(
      { name: clean },
      {
        onSuccess: (res) => {
          onCreated(res.tunnel, res.run)
          create.reset()
        },
        onError: (err) => setError(err.message),
      },
    )
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="sm:max-w-md">
        <SheetHeader>
          <SheetTitle>{t('tunnels.createTitle')}</SheetTitle>
          <SheetDescription>{t('tunnels.createBody')}</SheetDescription>
        </SheetHeader>
        <form onSubmit={submit} className="grid gap-3 px-4 pb-4">
          <Field>
            <FieldLabel>{t('tunnels.name')}</FieldLabel>
            <Input
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
              autoFocus
            />
          </Field>
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
          <SheetFooter className="flex-row justify-end p-0">
            <Button type="button" variant="ghost" onClick={onClose}>
              {t('cancel')}
            </Button>
            <Button
              type="submit"
              disabled={create.isPending || name.trim() === ''}
            >
              {t('tunnels.create')}
            </Button>
          </SheetFooter>
        </form>
      </SheetContent>
    </Sheet>
  )
}

// ref: 5923a909f433
