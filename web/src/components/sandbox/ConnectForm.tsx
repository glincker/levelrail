import { useState, type ReactNode } from 'react'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button, buttonVariants } from '@/components/ui/button'
import { CARD_SURFACE } from '@/components/ui/card'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { SecretInput } from '@/components/ui/secret-input'
import { cn } from '@/lib/utils'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import { CARD_URL, useConnectInstabox } from '../../queries/instabox'

const KEY_URL = 'https://instabox.sh'
const KEY_PREFIX = 'ibk_'
const SCOPES = ['machines:read', 'machines:write', 'machines:delete']

const isKeyShaped = (key: string) =>
  key.startsWith(KEY_PREFIX) &&
  key.length > KEY_PREFIX.length &&
  !/\s/.test(key)

function Step({
  number,
  title,
  children,
}: {
  number: number
  title: string
  children: ReactNode
}) {
  return (
    <div className="grid grid-cols-[2rem_minmax(0,1fr)] gap-x-3">
      <span
        aria-hidden="true"
        className="flex size-8 items-center justify-center rounded-full bg-tone-accent-soft text-sm font-semibold text-tone-accent tabular-nums"
      >
        {number}
      </span>
      <div className="min-w-0 space-y-3">
        <h3 className="pt-1 leading-snug font-semibold">{title}</h3>
        {children}
      </div>
    </div>
  )
}

function OutLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a
      href={href}
      target="_blank"
      rel="noreferrer"
      className={buttonVariants({ variant: 'outline', size: 'sm' })}
    >
      {children}
      <ExternalLinkGlassIcon aria-hidden="true" />
    </a>
  )
}

export function ConnectForm() {
  const t = useUntypedNamespaceT('instabox')
  const canWrite = useCanDeploy()
  const connect = useConnectInstabox()
  const [name, setName] = useState('InstaBox')
  const [apiKey, setApiKey] = useState('')
  // Judge the format only after the user has left the field or submitted.
  const [touched, setTouched] = useState(false)
  const key = apiKey.trim()
  const badFormat = touched && key !== '' && !isKeyShaped(key)
  const ready = name.trim() !== '' && key !== ''

  return (
    <section className={cn(CARD_SURFACE, '@container/connect overflow-clip')}>
      <div className="space-y-1 border-b border-border p-5">
        <h2 className="text-lg font-semibold tracking-tight text-balance">
          {t('connect.title')}
        </h2>
        <p className="text-sm text-pretty text-muted-foreground">
          {t('connect.billing')}
        </p>
      </div>
      <ol className="grid grid-cols-[minmax(0,1fr)] @3xl/connect:grid-cols-[minmax(0,1fr)_minmax(0,1.15fr)] @3xl/connect:grid-rows-[auto_1fr]">
        <li className="p-5">
          <Step number={1} title={t('connect.stepKey')}>
            <p className="text-sm text-muted-foreground">
              {t('connect.factScopes')}
            </p>
            <p className="flex flex-wrap gap-1">
              {SCOPES.map((scope) => (
                <code
                  key={scope}
                  className="rounded-inner bg-muted px-1.5 py-0.5 font-mono text-xs"
                >
                  {scope}
                </code>
              ))}
            </p>
            <OutLink href={KEY_URL}>{t('connect.getKey')}</OutLink>
          </Step>
        </li>
        <li className="border-t border-border p-5">
          <Step number={2} title={t('connect.stepCard')}>
            <p className="text-sm text-pretty text-muted-foreground">
              {t('connect.cardWhy')}
            </p>
            <OutLink href={CARD_URL}>{t('card.action')}</OutLink>
          </Step>
        </li>
        <li className="border-t border-border bg-(--glinr-surface-sunken) p-5 @3xl/connect:col-start-2 @3xl/connect:row-span-2 @3xl/connect:row-start-1 @3xl/connect:border-t-0 @3xl/connect:border-l">
          <Step number={3} title={t('connect.stepPaste')}>
            <form
              className="space-y-4"
              noValidate
              aria-busy={connect.isPending}
              onSubmit={(e) => {
                e.preventDefault()
                setTouched(true)
                if (!ready || !isKeyShaped(key) || connect.isPending) return
                connect.mutate(
                  { name: name.trim(), api_key: key },
                  {
                    onSuccess: () => {
                      setApiKey('')
                    },
                  },
                )
              }}
            >
              <Field data-invalid={badFormat}>
                <FieldLabel>{t('connect.apiKey')}</FieldLabel>
                <SecretInput
                  autoComplete="off"
                  spellCheck={false}
                  placeholder={`${KEY_PREFIX}...`}
                  className="font-mono"
                  value={apiKey}
                  onChange={(e) => {
                    setApiKey(e.target.value)
                    connect.reset()
                  }}
                  onBlur={() => {
                    setTouched(true)
                  }}
                />
                {badFormat ? (
                  <FieldError>{t('connect.keyFormat')}</FieldError>
                ) : (
                  <FieldDescription>{t('connect.keyHint')}</FieldDescription>
                )}
              </Field>
              <Field>
                <FieldLabel>{t('connect.name')}</FieldLabel>
                <Input
                  value={name}
                  onChange={(e) => {
                    setName(e.target.value)
                  }}
                />
              </Field>
              {connect.error ? (
                <p role="alert" className="text-sm text-destructive">
                  {connect.error.message}
                </p>
              ) : null}
              <div className="flex flex-wrap items-center gap-3">
                <Button
                  type="submit"
                  disabled={!canWrite || !ready || connect.isPending}
                >
                  {connect.isPending
                    ? t('connect.pending')
                    : t('connect.submit')}
                </Button>
                <p role="status" className="text-sm text-muted-foreground">
                  {connect.isPending ? t('connect.checking') : ''}
                </p>
              </div>
            </form>
            <ul className="space-y-1 border-t border-border pt-4 text-sm text-pretty text-muted-foreground">
              <li>{t('connect.factStored')}</li>
              <li>{t('connect.factExpiry')}</li>
            </ul>
          </Step>
        </li>
      </ol>
    </section>
  )
}

// ref: d648ce00c56b
