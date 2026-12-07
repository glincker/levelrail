import { useState, type FormEvent } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useHostingerConnect } from '../../queries/providerPool'
import { CloudProviderMark } from './CloudProviderMark'

const DEFAULT_LABEL = 'Hostinger'

// The token lives only in this state and is cleared on success; the API never returns it.
export function HostingerConnect() {
  const { t } = useTranslation('cloudAccounts')
  const connect = useHostingerConnect()
  const [open, setOpen] = useState(false)
  const [label, setLabel] = useState(DEFAULT_LABEL)
  const [token, setToken] = useState('')

  function close(next: boolean) {
    setOpen(next)
    if (!next) {
      setToken('')
      setLabel(DEFAULT_LABEL)
      connect.reset()
    }
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    connect.mutate(
      { label: label.trim() || DEFAULT_LABEL, token: token.trim() },
      {
        onSuccess: () => {
          setToken('')
        },
      },
    )
  }

  return (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        <CloudProviderMark provider="hostinger" className="size-4" />
        <PlusGlassIcon size="1.4em" aria-hidden="true" />
        {t('hostinger.connect')}
      </Button>
      <Dialog open={open} onOpenChange={close}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('hostinger.title')}</DialogTitle>
            <DialogDescription>{t('hostinger.description')}</DialogDescription>
          </DialogHeader>
          {connect.isSuccess ? (
            <div className="space-y-3">
              <p role="status" className="text-sm">
                {t('hostinger.verified', { name: connect.data.label })}
              </p>
              <Button
                size="sm"
                render={
                  <Link
                    to="/integrations/cloud-accounts/$id"
                    params={{ id: connect.data.id }}
                  />
                }
              >
                {t('hostinger.open')}
              </Button>
            </div>
          ) : (
            <form
              onSubmit={submit}
              className="grid gap-3 sm:grid-cols-[10rem_1fr_auto] sm:items-end"
            >
              <Field>
                <FieldLabel>{t('hostinger.name')}</FieldLabel>
                <Input
                  value={label}
                  onChange={(e) => {
                    setLabel(e.target.value)
                  }}
                  autoComplete="off"
                />
              </Field>
              <Field>
                <FieldLabel>{t('hostinger.token')}</FieldLabel>
                <Input
                  type="password"
                  value={token}
                  onChange={(e) => {
                    setToken(e.target.value)
                  }}
                  autoComplete="off"
                  spellCheck={false}
                  required
                />
              </Field>
              <Button
                type="submit"
                size="sm"
                disabled={connect.isPending || token.trim() === ''}
              >
                {connect.isPending
                  ? t('hostinger.verifying')
                  : t('hostinger.submit')}
              </Button>
              <FieldDescription className="sm:col-span-3">
                {t('hostinger.tokenHint')}
              </FieldDescription>
              {connect.isError ? (
                <Alert variant="destructive" className="sm:col-span-3">
                  <AlertDescription>{connect.error.message}</AlertDescription>
                </Alert>
              ) : null}
            </form>
          )}
        </DialogContent>
      </Dialog>
    </>
  )
}

// ref: c780b559562b
