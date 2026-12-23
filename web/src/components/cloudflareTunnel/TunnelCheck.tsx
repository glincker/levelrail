import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useCheckTunnelHostname } from '@/queries/cloudflareTunnel'
import { ServiceUrl } from './ServiceUrl'

/** Requests the public hostname and says what is wrong in one sentence. */
export function TunnelCheck({
  hostname = '',
}: Readonly<{ hostname?: string }>) {
  const { t } = useTranslation('cloudflareTunnel')
  const id = useId()
  const check = useCheckTunnelHostname()
  const [typed, setTyped] = useState<string | null>(null)
  const value = typed ?? hostname
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (value.trim()) check.mutate(value.trim())
  }
  return (
    <div className="space-y-2">
      <form onSubmit={submit} className="flex flex-wrap items-end gap-2">
        <Field className="min-w-48 flex-1">
          <FieldLabel htmlFor={id}>{t('check.label')}</FieldLabel>
          <Input
            id={id}
            value={value}
            placeholder={t('check.placeholder')}
            autoComplete="off"
            spellCheck={false}
            className="font-mono"
            onChange={(e) => setTyped(e.target.value)}
          />
        </Field>
        <Button
          type="submit"
          variant="outline"
          disabled={!value.trim() || check.isPending}
        >
          {check.isPending ? t('check.checking') : t('check.action')}
        </Button>
      </form>
      {check.data ? (
        <div role="status" className="space-y-1">
          <p
            className={
              check.data.result === 'ok'
                ? 'text-sm text-tone-success'
                : 'text-sm text-tone-warning'
            }
          >
            {t(`check.result.${check.data.result}`)}
          </p>
          {check.data.service ? (
            <ServiceUrl url={check.data.service} label={t('routes.use')} />
          ) : null}
        </div>
      ) : null}
      {check.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {check.error.message}
        </p>
      ) : null}
    </div>
  )
}
