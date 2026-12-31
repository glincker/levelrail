import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { useRootAnswer } from '../../hooks/useIsRoot'
import { emailProvidersQueryOptions } from '../../queries/emailProviders'

function SwitchRow({
  id,
  checked,
  label,
  hint,
  onChange,
}: Readonly<{
  id: string
  checked: boolean
  label: string
  hint: string
  onChange: (checked: boolean) => void
}>) {
  return (
    <div className="flex items-start gap-3">
      <Switch
        id={id}
        checked={checked}
        onCheckedChange={onChange}
        aria-label={label}
      />
      <label htmlFor={id} className="min-w-0 text-sm text-muted-foreground">
        <span className="block font-medium text-foreground">{label}</span>
        {hint}
      </label>
    </div>
  )
}

/** On by default for a template whose first visitor becomes the administrator or whose first login is public. */
export function TemplateHoldField({
  hold,
  onChange,
}: Readonly<{ hold: boolean; onChange: (hold: boolean) => void }>) {
  const { t } = useTranslation('templates')
  return (
    <section className="space-y-3" aria-labelledby="template-hold-title">
      <h3
        id="template-hold-title"
        className="text-sm font-medium text-foreground"
      >
        {t('setupOptions.holdTitle')}
      </h3>
      <SwitchRow
        id="template-hold"
        checked={hold}
        label={t('setupOptions.hold')}
        hint={hold ? t('setupOptions.holdHint') : t('setupOptions.openHint')}
        onChange={onChange}
      />
    </section>
  )
}

/** Sends the template's mail through a connected provider. Only root may hand out its credential. */
export function TemplateMailField({
  providerId,
  from,
  onChange,
}: Readonly<{
  providerId: string
  from: string
  onChange: (providerId: string, from: string) => void
}>) {
  const { t } = useTranslation('templates')
  const { root, failed, retry } = useRootAnswer()
  const providers = useQuery({
    ...emailProvidersQueryOptions(),
    enabled: root === true,
  })
  // A Mailgun API key cannot speak SMTP, the server refuses it.
  const usable = (providers.data ?? []).filter((p) => p.backend !== 'mailgun')
  const chosen = usable.find((p) => p.id === providerId)
  const nameOf = (p: (typeof usable)[number]) => p.name || p.backend

  const body = () => {
    if (failed) {
      return (
        <div className="flex flex-wrap items-center gap-2">
          <p className="text-sm text-muted-foreground">
            {t('setupOptions.mailFailed')}
          </p>
          <Button type="button" size="sm" variant="outline" onClick={retry}>
            {t('login.retry')}
          </Button>
        </div>
      )
    }
    if (root === undefined || (root && providers.isPending)) {
      return (
        <p className="text-sm text-muted-foreground" role="status">
          {t('setupOptions.mailLoading')}
        </p>
      )
    }
    if (!root) {
      return (
        <p className="text-sm text-muted-foreground">
          {t('setupOptions.mailRootOnly')}
        </p>
      )
    }
    if (providers.isError) {
      return (
        <LoadError
          error={providers.error}
          onRetry={() => void providers.refetch()}
        />
      )
    }
    const first = usable[0]
    if (!first) {
      return (
        <p className="text-sm text-muted-foreground">
          {t('setupOptions.mailNone')}{' '}
          <Link
            to="/settings/email"
            className="text-primary underline underline-offset-4"
          >
            {t('setupOptions.mailAdd')}
          </Link>
        </p>
      )
    }
    return (
      <>
        <SwitchRow
          id="template-mail"
          checked={chosen !== undefined}
          label={t('setupOptions.mail', { provider: nameOf(chosen ?? first) })}
          hint={t('setupOptions.mailHint')}
          onChange={(on) => {
            onChange(on ? (first.id ?? '') : '', from)
          }}
        />
        {chosen ? (
          <div className="grid gap-3 sm:grid-cols-2">
            {usable.length > 1 ? (
              <Field>
                <FieldLabel htmlFor="template-mail-provider">
                  {t('setupOptions.mailProvider')}
                </FieldLabel>
                <Select
                  value={providerId}
                  onValueChange={(v) => {
                    onChange(v ?? '', from)
                  }}
                >
                  <SelectTrigger id="template-mail-provider">
                    <SelectValue>{nameOf(chosen)}</SelectValue>
                  </SelectTrigger>
                  <SelectContent>
                    {usable.map((p) => (
                      <SelectItem key={p.id} value={p.id ?? ''}>
                        {nameOf(p)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            ) : null}
            <Field>
              <FieldLabel htmlFor="template-mail-from">
                {t('setupOptions.mailFrom')}
              </FieldLabel>
              <Input
                id="template-mail-from"
                type="email"
                value={from}
                onChange={(e) => {
                  onChange(providerId, e.target.value)
                }}
              />
              <FieldHint>{t('setupOptions.mailFromHint')}</FieldHint>
            </Field>
          </div>
        ) : null}
      </>
    )
  }

  return (
    <section className="space-y-3" aria-labelledby="template-mail-title">
      <h3
        id="template-mail-title"
        className="text-sm font-medium text-foreground"
      >
        {t('setupOptions.mailTitle')}
      </h3>
      {body()}
    </section>
  )
}

// ref: af10b22c48fe
