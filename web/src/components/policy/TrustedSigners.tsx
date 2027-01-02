import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import {
  trustedSignersQueryOptions,
  useAddTrustedSigner,
  useRemoveTrustedSigner,
  useTestTrustedSigners,
} from '../../queries/trustedSigners'
import { TruncatedText } from '@/components/ui/TruncatedText'

type AddMode = 'key' | 'keyless'

export function TrustedSigners({ disabled }: { disabled: boolean }) {
  const { t } = useTranslation('deployPolicies')
  const trusted = useQuery(trustedSignersQueryOptions())
  const data = trusted.data
  const add = useAddTrustedSigner()
  const remove = useRemoveTrustedSigner()
  const test = useTestTrustedSigners()
  const [mode, setMode] = useState<AddMode>('key')
  const [removing, setRemoving] = useState<{
    label: string
    name: string
  } | null>(null)
  const [pem, setPem] = useState('')
  const [issuer, setIssuer] = useState('')
  const [subject, setSubject] = useState('')
  const [image, setImage] = useState('')
  const signers = data?.signers ?? []

  function onAdd() {
    const body =
      mode === 'key'
        ? { public_key_pem: pem }
        : { issuer: issuer.trim(), subject: subject.trim() }
    add.mutate(body, {
      onSuccess: () => {
        setPem('')
        setIssuer('')
        setSubject('')
      },
    })
  }

  return (
    <section className="space-y-3" aria-label={t('trusted.title')}>
      <h2 className="text-sm font-medium">{t('trusted.title')}</h2>
      {signers.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('trusted.empty')}</p>
      ) : (
        <ul className="divide-y rounded-md border">
          {signers.map((s) => (
            <li
              key={s.label}
              className="flex items-center justify-between gap-3 p-2"
            >
              <div className="flex min-w-0 items-center gap-2">
                <Badge variant="outline">{t(`trusted.kind.${s.kind}`)}</Badge>
                <TruncatedText
                  as="span"
                  text={
                    (s.kind === 'key'
                      ? s.fingerprint
                      : `${s.issuer ?? ''} ${s.subject ?? ''}`) ?? ''
                  }
                  className="truncate font-mono text-xs"
                />
              </div>
              <Button
                variant="ghost"
                size="icon"
                disabled={disabled || remove.isPending}
                aria-label={t('trusted.remove')}
                onClick={() => {
                  setRemoving({
                    label: s.label,
                    name:
                      (s.kind === 'key'
                        ? s.fingerprint
                        : `${s.issuer ?? ''} ${s.subject ?? ''}`) ?? s.label,
                  })
                }}
              >
                <TrashGlassIcon className="size-4" />
              </Button>
            </li>
          ))}
        </ul>
      )}
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) setRemoving(null)
        }}
        tone="destructive"
        title={t('trusted.confirmTitle')}
        description={t('trusted.confirmBody', { signer: removing?.name ?? '' })}
        confirmLabel={t('trusted.remove')}
        onConfirm={() => {
          if (removing) remove.mutate(removing.label)
          setRemoving(null)
        }}
      />
      <div
        role="group"
        aria-label={t('trusted.title')}
        className="flex flex-wrap items-start gap-2"
      >
        <Button
          aria-pressed={mode === 'key'}
          variant={mode === 'key' ? 'secondary' : 'outline'}
          size="sm"
          onClick={() => {
            setMode('key')
          }}
        >
          {t('trusted.kind.key')}
        </Button>
        <Button
          aria-pressed={mode === 'keyless'}
          variant={mode === 'keyless' ? 'secondary' : 'outline'}
          size="sm"
          onClick={() => {
            setMode('keyless')
          }}
        >
          {t('trusted.kind.keyless')}
        </Button>
        {mode === 'key' ? (
          <Textarea
            aria-label={t('trusted.pemLabel')}
            className="min-h-9 w-72 font-mono text-xs"
            disabled={disabled}
            placeholder={t('trusted.pemPlaceholder')}
            value={pem}
            onChange={(e) => {
              setPem(e.target.value)
            }}
          />
        ) : (
          <>
            <Input
              aria-label={t('trusted.issuerLabel')}
              className="w-56"
              disabled={disabled}
              placeholder={t('trusted.issuerPlaceholder')}
              value={issuer}
              onChange={(e) => {
                setIssuer(e.target.value)
              }}
            />
            <Input
              aria-label={t('trusted.subjectLabel')}
              className="w-64"
              disabled={disabled}
              placeholder={t('trusted.subjectPlaceholder')}
              value={subject}
              onChange={(e) => {
                setSubject(e.target.value)
              }}
            />
          </>
        )}
        <Button size="sm" disabled={disabled || add.isPending} onClick={onAdd}>
          <PlusGlassIcon className="size-4" />
          {t('trusted.add')}
        </Button>
      </div>
      {trusted.isError && !data ? (
        <LoadError
          error={trusted.error}
          onRetry={() => void trusted.refetch()}
        />
      ) : null}
      {add.error ? (
        <Banner variant="critical" title={add.error.message} />
      ) : null}
      {remove.error ? (
        <Banner variant="critical" title={remove.error.message} />
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        <Input
          aria-label={t('trusted.testLabel')}
          className="w-96 max-w-full"
          placeholder={t('trusted.testPlaceholder')}
          value={image}
          onChange={(e) => {
            setImage(e.target.value)
          }}
        />
        <Button
          variant="outline"
          size="sm"
          disabled={disabled || test.isPending || image.trim() === ''}
          onClick={() => {
            test.mutate(image.trim())
          }}
        >
          {t('trusted.test')}
        </Button>
      </div>
      {test.data ? (
        <p className="text-xs text-muted-foreground">
          {test.data.verdict}
          {test.data.signer ? ` (${test.data.signer})` : ''}
          {test.data.reason ? ` (${test.data.reason})` : ''}
        </p>
      ) : null}
      {test.error ? (
        <Banner variant="critical" title={test.error.message} />
      ) : null}
    </section>
  )
}

// ref: 6e605857079e
