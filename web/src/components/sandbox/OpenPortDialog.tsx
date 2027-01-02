import { useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useOpenPort, type PortAccess } from '../../queries/instabox'

// The server refuses privileged ports.
const MIN_PORT = 1024
const MAX_PORT = 65535

// Only web links become anchors; anything else from the provider is plain text.
const isWebUrl = (value: string) => /^https?:\/\//i.test(value)

export default function OpenPortDialog({
  account,
  box,
  boxName,
  onClose,
}: {
  account: string
  box: string
  boxName: string
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('instabox')
  const open = useOpenPort(account, box)
  const [port, setPort] = useState('')
  const [access, setAccess] = useState<PortAccess>('private')
  const portNumber = Number(port)
  const valid =
    Number.isInteger(portNumber) &&
    portNumber >= MIN_PORT &&
    portNumber <= MAX_PORT
  const result = open.data
  const link = result ? result.token_url || result.url : ''

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="sm"
      title={t('port.title')}
      subtitle={boxName}
    >
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (!valid || open.isPending) return
          open.mutate({ port: portNumber, access })
        }}
      >
        <Field>
          <FieldLabel>{t('port.port')}</FieldLabel>
          <Input
            inputMode="numeric"
            value={port}
            onChange={(e) => {
              setPort(e.target.value)
              open.reset()
            }}
          />
          {port !== '' && !valid ? (
            <p role="alert" className="text-sm text-destructive">
              {t('port.range', { min: MIN_PORT, max: MAX_PORT })}
            </p>
          ) : null}
        </Field>
        <div className="space-y-1.5">
          <p className="text-sm font-medium">{t('port.access')}</p>
          <SegmentedControl
            aria-label={t('port.access')}
            value={access}
            onValueChange={(next) => {
              setAccess(next)
              open.reset()
            }}
            options={[
              { value: 'private', label: t('port.private') },
              { value: 'public', label: t('port.public') },
            ]}
          />
        </div>
        {access === 'public' ? (
          <Alert variant="warning">
            <AlertDescription>{t('port.publicWarning')}</AlertDescription>
          </Alert>
        ) : null}
        {open.error ? (
          <p role="alert" className="text-sm text-destructive">
            {open.error.message}
          </p>
        ) : null}
        {result ? (
          <div className="space-y-1" aria-live="polite">
            <div className="flex items-center gap-2">
              {isWebUrl(link) ? (
                <TruncatedText
                  as="a"
                  text={result.url}
                  className="text-sm underline underline-offset-2"
                  tagProps={{
                    href: link,
                    target: '_blank',
                    rel: 'noreferrer',
                  }}
                />
              ) : (
                <TruncatedText text={result.url} className="text-sm" />
              )}
              <CopyButton value={link} aria-label={t('port.copy')} />
            </div>
            {result.access === 'private' && result.token_url ? (
              <p className="text-xs text-muted-foreground">
                {t('port.tokenNote')}
              </p>
            ) : null}
          </div>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('close')}
          </Button>
          <Button type="submit" disabled={!valid || open.isPending}>
            {open.isPending ? t('port.pending') : t('port.submit')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 7e1f092fad51
