import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { BriefText } from '@/components/ui/brief-text'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { useDomainKeyGate, useSetDomainKeyGate } from '../queries/domainApiKeys'
import { DomainApiKeyList } from './DomainApiKeyList'
import { LoadError } from './LoadError'
import { SettingSummary } from './domains/SettingSummary'

// Requires an API key on every request to one domain.
export function DomainApiKeysControl({
  appName,
  domain,
}: {
  appName: string
  domain: string
}) {
  const { t } = useTranslation('domainApiKeys')
  const {
    data: gate,
    isLoading,
    error,
    refetch,
  } = useDomainKeyGate(appName, domain)
  const setGate = useSetDomainKeyGate(appName, domain)
  const [open, setOpen] = useState(false)
  const [header, setHeader] = useState<string | null>(null)
  const [confirming, setConfirming] = useState<'require' | 'open' | null>(null)

  if (isLoading) {
    return <Skeleton className="h-7 w-full" aria-hidden="true" />
  }
  if (!gate) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }

  const headerName = header ?? gate.header_name
  const save = (enabled: boolean, confirm?: boolean) => {
    setGate.mutate(
      { enabled, header_name: headerName.trim(), confirm },
      {
        onSuccess: () => {
          setConfirming(null)
          setHeader(null)
        },
      },
    )
  }

  return (
    <SettingSummary
      status={
        <Badge
          variant={gate.enabled ? 'success' : 'muted'}
          className="shrink-0"
        >
          <KeyGlassIcon className="size-4.5" aria-hidden="true" />
          {gate.enabled ? t('on') : t('off')}
        </Badge>
      }
      summary={t('keyCount', { count: gate.active_keys })}
      note={gate.pending ? t('pending') : undefined}
      editLabel={t('manage')}
      closeLabel={t('close')}
      editing={open}
      onEditingChange={setOpen}
    >
      <div className="mt-3 space-y-3">
        <BriefText text={t('help')} />
        <Field>
          <FieldLabel htmlFor={`api-key-header-${domain}`}>
            {t('headerLabel')}
          </FieldLabel>
          <Input
            id={`api-key-header-${domain}`}
            autoComplete="off"
            value={headerName}
            onChange={(e) => setHeader(e.target.value)}
            disabled={setGate.isPending}
          />
          <FieldDescription>{t('headerHelp')}</FieldDescription>
        </Field>
        {setGate.isError && confirming === null ? (
          <Alert variant="destructive">
            <AlertDescription>{setGate.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <div className="flex flex-wrap gap-2">
          {gate.enabled ? (
            <>
              <Button
                type="button"
                size="sm"
                disabled={setGate.isPending || header === null}
                onClick={() => save(true)}
              >
                {t('saveHeader')}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={setGate.isPending}
                onClick={() => setConfirming('open')}
              >
                {t('stop')}
              </Button>
            </>
          ) : (
            <Button
              type="button"
              size="sm"
              disabled={setGate.isPending}
              onClick={() =>
                gate.active_keys === 0 ? setConfirming('require') : save(true)
              }
            >
              {t('require')}
            </Button>
          )}
        </div>
        <DomainApiKeyList appName={appName} domain={domain} />
      </div>
      <ConfirmDialog
        open={confirming !== null}
        onOpenChange={(next) => {
          if (!next) {
            setConfirming(null)
            setGate.reset()
          }
        }}
        title={
          confirming === 'open'
            ? t('stopTitle', { domain })
            : t('requireTitle', { domain })
        }
        description={
          confirming === 'open'
            ? t('stopBody', { domain })
            : t('requireBody', { domain })
        }
        confirmLabel={confirming === 'open' ? t('stop') : t('require')}
        tone="destructive"
        pending={setGate.isPending}
        error={setGate.error?.message}
        onConfirm={() =>
          confirming === 'open' ? save(false) : save(true, true)
        }
      />
    </SettingSummary>
  )
}
