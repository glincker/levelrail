import { useTranslation } from 'react-i18next'
import type { FieldErrors, UseFormRegister } from 'react-hook-form'
import {
  EyeGlassIcon,
  EyeOffGlassIcon,
  LockGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { formatAge } from '@/lib/format'
import type { SecretKeyValueFormValues } from '@/lib/secretKeyValueSchema'

// Shown by SecretsEditor and SharedEnvSecretsCard in place of their own
// form once a 501 has been seen: the server-side gap (no APP_MASTER_KEY)
// isn't something a different key/value or a retry fixes, and there is no
// GET either could poll to learn the master key was configured after the
// fact, so a page reload is what re-checks on next submit.
export function SecretNotConfiguredCard({ title }: { title: string }) {
  const { t } = useTranslation('panelCopy')
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <LockGlassIcon className="size-5" />
          {title}
        </CardTitle>
      </CardHeader>
      <CardContent>
        <Alert variant="destructive">
          <AlertTitle>{t('secret.notConfigured')}</AlertTitle>
          <AlertDescription>{t('secret.notConfiguredBody')}</AlertDescription>
        </Alert>
      </CardContent>
    </Card>
  )
}

// Shown next to a secret row by SecretsEditor and SharedEnvSecretsCard:
// its last-set/rotated age (SecretKeyState.updatedAt /
// SharedEnvVar.updatedAt), plus a "Needs rotation" warning pill once the
// control plane's stale flag (SecretKeyState.stale / SharedEnvVar.stale,
// computed server-side from APP_SECRET_ROTATION_WARN_DAYS) is set.
// updatedAt undefined renders nothing rather than "unknown": a row this
// component has never fetched an age for (e.g. a plain, non-secret
// shared var) should stay silent, not imply staleness.
export function SecretAgeBadge({
  updatedAt,
  stale,
}: {
  updatedAt: string | undefined
  stale: boolean | undefined
}) {
  const { t } = useTranslation('panelCopy')
  if (!updatedAt) return null
  return (
    <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
      <span>{t('secret.set', { age: formatAge(updatedAt) })}</span>
      {stale ? (
        <Badge variant="warning">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          {t('secret.needsRotation')}
        </Badge>
      ) : null}
    </span>
  )
}

// Key + masked-value-with-reveal-toggle fields, shared by SecretsEditor
// (an app's own secrets) and SharedEnvSecretsCard (project/organization/
// environment-scoped secret shared vars): identical input shape, only the
// surrounding card, key list, and submit mutation differ per caller.
// revealValue/onToggleReveal are controlled by the caller so it can reset
// the toggle to hidden alongside its own form reset on a successful save.
export function SecretKeyValueFields({
  idPrefix,
  register,
  errors,
  revealValue,
  onToggleReveal,
  inline = false,
}: {
  inline?: boolean
  idPrefix: string
  register: UseFormRegister<SecretKeyValueFormValues>
  errors: FieldErrors<SecretKeyValueFormValues>
  revealValue: boolean
  onToggleReveal: () => void
}) {
  const { t } = useTranslation('panelCopy')
  return (
    <FieldGroup
      className={
        inline ? 'sm:grid sm:grid-cols-[12rem_minmax(0,1fr)]' : undefined
      }
    >
      <Field>
        <FieldLabel htmlFor={`${idPrefix}-key`}>{t('secret.key')}</FieldLabel>
        <Input
          id={`${idPrefix}-key`}
          className="font-mono"
          placeholder="API_KEY"
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          {...register('key')}
        />
        <FieldError errors={errors.key ? [errors.key] : undefined} />
      </Field>
      <Field>
        <FieldLabel htmlFor={`${idPrefix}-value`}>
          {t('secret.value')}
        </FieldLabel>
        <div className="relative">
          <Input
            id={`${idPrefix}-value`}
            type={revealValue ? 'text' : 'password'}
            className="pr-9 font-mono"
            placeholder={t('secret.valuePlaceholder')}
            autoComplete="off"
            {...register('value')}
          />
          <button
            type="button"
            onClick={onToggleReveal}
            aria-label={revealValue ? t('secret.hide') : t('secret.show')}
            aria-pressed={revealValue}
            className="absolute inset-y-0 right-0 flex w-9 items-center justify-center text-muted-foreground hover:text-foreground"
          >
            {revealValue ? (
              <EyeOffGlassIcon className="size-5" />
            ) : (
              <EyeGlassIcon className="size-5" />
            )}
          </button>
        </div>
        <FieldError errors={errors.value ? [errors.value] : undefined} />
      </Field>
    </FieldGroup>
  )
}
