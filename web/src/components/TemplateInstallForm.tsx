import { isHeld } from '../lib/heldAction'
import { PendingApprovalNotice } from './PendingApprovalNotice'
import { useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  KeyGlassIcon,
  RocketGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useAccessSetup } from '../queries/accessSetup'
import { useInstallTemplate } from '../queries/composeStack'
import type { TemplateEnvPrompt, TemplateManifest } from '../types/compose'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { defaultTemplateDomain } from './templateDomainDefaults'
import { useTemplateName } from '../hooks/useTemplateName'
import { landingService } from '../lib/templateLanding'
import { TemplateProtectSection } from './templates/TemplateProtectSection'
import { HostWarnings } from './templates/HostWarnings'
import { ExistingDatabasePicker } from './templates/ExistingDatabasePicker'

const NAME_PATTERN = /^[a-z][a-z0-9-]{0,39}$/

// Install form for a manifest template: one field per env prompt (generated
// ones are shown, not asked), one optional domain per offered service.
export function TemplateInstallForm({
  manifest,
}: {
  manifest: TemplateManifest
}) {
  const { t } = useTranslation('compose')
  const { t: tSetup } = useTranslation('appSetup')
  const navigate = useNavigate()
  const install = useInstallTemplate(manifest.id)
  const [name, setName] = useState('')
  const [env, setEnv] = useState<Record<string, string>>({})
  const [domains, setDomains] = useState<Record<string, string>>({})
  const [error, setError] = useState<string | null>(null)
  const [protect, setProtect] = useState(false)
  const [targetId, setTargetId] = useState('')
  const [database, setDatabase] = useState('')

  const access = useAccessSetup()
  const baseDomain = access.data?.current.apps_base_domain.trim() ?? ''

  const prompts = manifest.env ?? []
  const generated = prompts.filter((p) => p.generate)
  // Required first; optional prompts that already have a default go under Advanced.
  const asked = prompts
    .filter((p) => !p.generate)
    .sort((a, b) => Number(!!b.required) - Number(!!a.required))
  const main = asked.filter((p) => p.required || !p.default)
  const advanced = asked.filter((p) => !p.required && p.default)

  const freeName = useTemplateName(manifest.id, name)
  const slug = name || freeName.suggested || manifest.id
  const defaultDomain = (service: string, index: number) =>
    defaultTemplateDomain(slug, service, index, baseDomain)
  const envValue = (p: TemplateEnvPrompt) => env[p.key] ?? p.default ?? ''
  const domainValue = (service: string, index: number) =>
    domains[service] ?? defaultDomain(service, index)

  const pick = (m: Record<string, string>) =>
    Object.fromEntries(Object.entries(m).filter(([, v]) => v.trim() !== ''))
  const input = () => ({
    name: name || freeName.suggested,
    env: pick(Object.fromEntries(asked.map((p) => [p.key, envValue(p)]))),
    domains: pick(
      Object.fromEntries(
        (manifest.domains ?? []).map((d, i) => [
          d.service,
          domainValue(d.service, i),
        ]),
      ),
    ),
    protect: protect ? { target_id: targetId || undefined } : undefined,
    existing_database: database || undefined,
  })

  const hostWarnings = install.data?.host_warnings ?? []
  const openApp = () => {
    const res = install.data
    const first = res ? landingService(res) : undefined
    if (res && first) {
      void navigate({
        to: '/apps/$name/services',
        params: { name: first.name },
        search: { installed: res.app_id },
      })
    }
  }

  const submit = () => {
    if (name && !NAME_PATTERN.test(name)) {
      setError(t('install.nameHint'))
      return
    }
    const missing = asked.find((p) => p.required && !envValue(p).trim())
    if (missing) {
      setError(
        t('install.requiredMissing', { field: missing.label ?? missing.key }),
      )
      return
    }
    setError(null)
    install.mutate(input(), {
      onSuccess: (res) => {
        const missed = (res.protection?.items ?? []).filter(
          (i) => i.status !== 'created',
        )
        // No items and no target outcome means the server never got to scheduling.
        const report = res.protection
        const unreported =
          protect &&
          (!report ||
            (!report.items?.length && !report.target && !report.target_gap))
        toast.add({
          title: t('install.success', { app: res.app_id }),
          description: unreported
            ? (report?.notes?.[0] ?? t('protect.unreported'))
            : missed.length
              ? t('protect.missed', {
                  count: missed.length,
                  reason: missed[0]?.reason ?? '',
                })
              : undefined,
          type: unreported || missed.length ? 'warning' : 'success',
        })
        // Host warnings stay on screen until the user moves on.
        const first = res.host_warnings?.length
          ? undefined
          : landingService(res)
        if (first) {
          void navigate({
            to: '/apps/$name/services',
            params: { name: first.name },
            search: { installed: res.app_id },
          })
        }
      },
    })
  }

  const renderPrompt = (p: TemplateEnvPrompt) => (
    <Field key={p.key}>
      <FieldLabel htmlFor={`template-env-${p.key}`}>
        {p.label ?? p.key}
      </FieldLabel>
      <Input
        id={`template-env-${p.key}`}
        type={p.secret ? 'password' : 'text'}
        aria-required={p.required}
        value={envValue(p)}
        onChange={(e) => {
          setEnv({ ...env, [p.key]: e.target.value })
        }}
      />
      {p.description ? <FieldHint>{p.description}</FieldHint> : null}
    </Field>
  )

  return (
    <form
      className="space-y-4 rounded-lg border border-border bg-card p-4"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <div className="space-y-1">
        <h2 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
          {t('install.title')}
        </h2>
        <p className="text-sm text-muted-foreground">
          {t('install.description')}
        </p>
      </div>
      <Field>
        <FieldLabel htmlFor="template-install-name">
          {t('install.nameLabel')}
        </FieldLabel>
        <Input
          id="template-install-name"
          placeholder={freeName.suggested ?? t('install.namePlaceholder')}
          aria-invalid={freeName.taken}
          value={name}
          onChange={(e) => {
            setName(e.target.value)
          }}
        />
        <FieldHint>{t('install.nameHint')}</FieldHint>
        {freeName.taken ? (
          <p role="alert" className="text-xs text-tone-danger">
            {tSetup('nameCheck.taken', { name })}
          </p>
        ) : !name && freeName.suggested ? (
          <FieldHint>
            {tSetup('nameCheck.installsAs', { name: freeName.suggested })}
          </FieldHint>
        ) : null}
      </Field>
      {main.map(renderPrompt)}
      {advanced.length ? (
        <details className="group rounded-md border border-border px-3 py-2">
          <summary className="cursor-pointer text-sm font-medium text-foreground">
            {t('install.advanced', { count: advanced.length })}
          </summary>
          <div className="mt-3 space-y-4">{advanced.map(renderPrompt)}</div>
        </details>
      ) : null}
      {generated.length ? (
        <ul className="space-y-1">
          {generated.map((p) => (
            <li key={p.key} className="flex items-start gap-2 text-sm">
              <KeyGlassIcon
                className="mt-0.5 size-5 shrink-0 text-muted-foreground"
                aria-hidden="true"
              />
              <span>
                <span className="font-medium text-foreground">
                  {p.label ?? p.key}
                </span>
                <span className="text-muted-foreground">
                  , {t('install.generatedHint')}
                </span>
              </span>
            </li>
          ))}
        </ul>
      ) : null}
      {(manifest.domains ?? []).map((d, i) => (
        <Field key={d.service}>
          <FieldLabel htmlFor={`template-domain-${d.service}`}>
            {t('install.domainLabel', { service: d.service, port: d.port })}
          </FieldLabel>
          <Input
            id={`template-domain-${d.service}`}
            placeholder={t('install.domainPlaceholder')}
            value={domainValue(d.service, i)}
            onChange={(e) => {
              setDomains({
                ...domains,
                [d.service]: e.target.value.trim().toLowerCase(),
              })
            }}
          />
          <FieldHint>{d.description ?? t('install.domainHint')}</FieldHint>
        </Field>
      ))}
      <ExistingDatabasePicker
        templateId={manifest.id}
        value={database}
        onChange={setDatabase}
      />
      <TemplateProtectSection
        templateId={manifest.id}
        enabled={protect}
        onEnabledChange={setProtect}
        targetId={targetId}
        onTargetChange={setTargetId}
        input={input}
      />
      {isHeld(install.error) ? (
        <PendingApprovalNotice />
      ) : error || install.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{error ?? install.error?.message}</AlertDescription>
        </Alert>
      ) : null}
      {hostWarnings.length ? (
        <HostWarnings warnings={hostWarnings} onContinue={openApp} />
      ) : null}
      <div className="flex justify-end">
        <Button
          type="submit"
          disabled={
            install.isPending || freeName.taken || hostWarnings.length > 0
          }
        >
          <RocketGlassIcon size="1.4em" />
          {install.isPending ? t('install.working') : t('install.submit')}
        </Button>
      </div>
    </form>
  )
}
