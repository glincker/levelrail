import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ApiError } from '../../lib/apiError'
import { cleanHost, suggestStatusHost } from '../../lib/statusDomain'
import { ingressSettingsQueryOptions } from '../../queries/domains'
import {
  useSaveStatusPageSettings,
  type StatusPageSettings,
} from '../../queries/statusPage'
import { Gate } from './Gate'

export function DomainHostForm({
  settings,
  isRoot,
}: {
  settings: StatusPageSettings
  isRoot: boolean
}) {
  const { t } = useTranslation('statusPage')
  const [host, setHost] = useState(settings.custom_domain)
  const ingress = useQuery({ ...ingressSettingsQueryOptions(), retry: false })
  const save = useSaveStatusPageSettings()
  const suggestion = suggestStatusHost(
    ingress.data?.apps_base_domain,
    ingress.data?.primary_domain,
  )
  const cleaned = cleanHost(host)
  const status = save.error instanceof ApiError ? save.error.status : undefined
  const needsConfirm =
    save.error instanceof ApiError &&
    save.error.code === 'dashboard_risk_unconfirmed'

  function submit(next: string, confirmed = false) {
    setHost(next)
    save.mutate({
      ...settings,
      custom_domain: next,
      ...(confirmed ? { confirm_dashboard_risk: true } : {}),
    })
  }

  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        submit(host.trim())
      }}
    >
      <Field>
        <FieldLabel htmlFor="sp-domain">{t('domain.host')}</FieldLabel>
        <Input
          id="sp-domain"
          value={host}
          readOnly={!isRoot}
          spellCheck={false}
          autoCapitalize="none"
          placeholder={suggestion ?? 'status.example.com'}
          aria-invalid={save.isError}
          aria-describedby={save.isError ? 'sp-domain-error' : 'sp-domain-hint'}
          className="font-mono"
          onChange={(e) => {
            setHost(e.target.value)
            save.reset()
          }}
        />
        {save.isError ? (
          <div id="sp-domain-error" role="alert" className="space-y-1">
            <p role="alert" className="text-sm text-destructive">
              {save.error.message}
            </p>
            {status === 400 || status === 409 || status === 403 ? (
              <p className="text-xs text-muted-foreground">
                {status === 403
                  ? t('perm.domainRoot')
                  : needsConfirm
                    ? t('domain.riskHint')
                    : t(status === 409 ? 'domain.fix409' : 'domain.fix400')}
              </p>
            ) : null}
          </div>
        ) : (
          <FieldDescription id="sp-domain-hint">
            {t('domain.hostHint')}
          </FieldDescription>
        )}
      </Field>
      <div className="flex flex-wrap items-center gap-2">
        <Gate reason={isRoot ? null : t('perm.domainRoot')}>
          {({ disabled, describedBy }) => (
            <Button
              type="submit"
              size="sm"
              aria-describedby={describedBy}
              disabled={
                disabled ||
                save.isPending ||
                host.trim() === settings.custom_domain
              }
            >
              {save.isPending ? t('settings.saving') : t('domain.save')}
            </Button>
          )}
        </Gate>
        {isRoot && host && cleaned !== host.trim() ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              setHost(cleaned)
              save.reset()
            }}
          >
            {t('domain.use', { host: cleaned })}
          </Button>
        ) : null}
        {isRoot && suggestion && suggestion !== host.trim() ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              setHost(suggestion)
              save.reset()
            }}
          >
            {t('domain.use', { host: suggestion })}
          </Button>
        ) : null}
        {isRoot && needsConfirm ? (
          <Button
            type="button"
            size="sm"
            variant="destructive"
            disabled={save.isPending}
            onClick={() => {
              submit(host.trim(), true)
            }}
          >
            {t('domain.confirmRisk')}
          </Button>
        ) : null}
        {isRoot && settings.custom_domain ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={save.isPending}
            onClick={() => {
              submit('')
            }}
          >
            {t('domain.remove')}
          </Button>
        ) : null}
      </div>
    </form>
  )
}

// ref: f586e61d7975
