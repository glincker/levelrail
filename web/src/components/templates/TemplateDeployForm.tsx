import { isHeld } from '../../lib/heldAction'
import { PendingApprovalNotice } from '../PendingApprovalNotice'
import { useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { recordRecentTemplate } from '../../queries/templateFavorites'
import { DraftBanner } from '../DraftBanner'
import { useDraft } from '../../hooks/useDraft'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  ChevronRightGlassIcon,
  RocketGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useInstallTemplate } from '../../queries/composeStack'
import {
  buildInstallPayload,
  groupEnvPrompts,
  validateTemplateForm,
  type FormErrors,
  type FormValues,
} from '../../lib/templateForm'
import { appSlug } from '../../lib/templateSummary'
import { landingService } from '../../lib/templateLanding'
import { useProjectListOptional } from '../../queries/projects'
import { defaultCreateProject } from '../../lib/createProject'
import { resolveSubmittedProjectId } from '../../lib/createResourcePlacement'
import { NO_PROJECT_VALUE, ProjectSelectField } from '../PlacementFields'
import type {
  TemplateAccess,
  TemplateEnvPrompt,
  TemplateMail,
  TemplateManagedDatabase,
  TemplateManifest,
} from '../../types/compose'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { SecretInput } from '@/components/ui/secret-input'
import { Field, FieldError, FieldHint, FieldLabel } from '@/components/ui/field'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { TemplateGeneratedField } from './TemplateGeneratedField'
import { TemplateFileField } from './TemplateFileField'
import { TemplateGrantDialog } from './TemplateGrantDialog'
import { ManagedDatabaseField } from './ManagedDatabaseOption'
import { TemplateHoldField, TemplateMailField } from './TemplateSetupOptions'
import { TemplateInstallBlock } from './TemplateInstallBlock'
import { HostWarnings } from './HostWarnings'
import { FirstAnswerStatus } from './FirstAnswerStatus'
import { TemplateHardwareNotice } from './TemplateHardwareNotice'
import { NodePicker } from '../NodePicker'
import { NodeTargetChip } from '../NodeTargetChip'
import { useNodeParam } from '../../hooks/useNodeParam'
import { ApiError } from '../../lib/apiError'
import { NodeFullHint } from '../NodeFullHint'
import {
  classifyInstallBlock,
  grantsToReview,
} from '../../lib/templatePlatform'
import type { TemplateCapability } from '../../queries/serviceTemplates'

// The API names the offending key in its byte-limit error.
function isSizeError(message: string, key: string): boolean {
  return message.includes(key) && /byte limit/.test(message)
}

function EnvField({
  prompt,
  value,
  error,
  sizeError,
  onChange,
}: {
  prompt: TemplateEnvPrompt
  value: string
  error?: string
  sizeError?: string
  onChange: (value: string) => void
}) {
  const { t } = useTranslation('templates')
  const id = `template-env-${prompt.key}`
  if (prompt.type === 'file') {
    return (
      <TemplateFileField
        prompt={prompt}
        value={value}
        error={error}
        sizeError={sizeError}
        onChange={onChange}
      />
    )
  }
  const required = !!error || (prompt.required && !prompt.default)
  const ValueInput = prompt.secret ? SecretInput : Input
  return (
    <Field>
      <FieldLabel htmlFor={id}>
        {prompt.label ?? prompt.key}
        {required ? (
          <span className="text-destructive" aria-hidden="true">
            *
          </span>
        ) : null}
      </FieldLabel>
      <ValueInput
        id={id}
        placeholder={prompt.default}
        aria-required={required}
        aria-invalid={!!error}
        aria-describedby={error ? `${id}-error` : undefined}
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
      {error ? (
        <FieldError id={`${id}-error`}>
          {t('form.errors.required', { field: prompt.label ?? prompt.key })}
        </FieldError>
      ) : prompt.description ? (
        <FieldHint>{prompt.description}</FieldHint>
      ) : null}
    </Field>
  )
}

/** Inline install form for a manifest template: required first, generated secrets, optional collapsed, one Deploy button. */
export function TemplateDeployForm({
  manifest,
  capabilities,
  database,
  access,
  mail,
  nodeParam,
}: {
  manifest: TemplateManifest
  capabilities?: TemplateCapability[]
  database?: TemplateManagedDatabase
  access?: TemplateAccess
  mail?: TemplateMail
  /** Raw `node` link param; validated here, an explicit picker choice wins. */
  nodeParam?: string
}) {
  const { t } = useTranslation('templates')
  const navigate = useNavigate()
  const install = useInstallTemplate(manifest.id)
  const queryClient = useQueryClient()
  const prompts = manifest.env ?? []
  const projects = useProjectListOptional().data ?? []
  const groups = groupEnvPrompts(prompts)
  const draft = useDraft<FormValues>(
    `template-deploy:${manifest.id}`,
    {
      name: '',
      env: {},
      customDomain: false,
      domains: {},
      project: defaultCreateProject(),
    },
    {
      // A stored provider can be gone, and opening early must be a fresh choice.
      omit: [
        ...prompts.filter((p) => p.secret).map((p) => p.key),
        'mailProvider',
        'openBeforeSetup',
      ],
    },
  )
  const target = useNodeParam(nodeParam)
  const linkedNode = target.status === 'ready' ? target.node.id : ''
  const values = { ...draft.value, node: draft.value.node ?? linkedNode }
  const setValues = draft.setValue
  const [errors, setErrors] = useState<FormErrors>({})
  const [optionalOpen, setOptionalOpen] = useState(false)
  const [attempted, setAttempted] = useState(false)
  const [reviewOpen, setReviewOpen] = useState(false)
  const [allowMismatch, setAllowMismatch] = useState(false)
  const [installed, setInstalled] = useState<{
    name: string
    since: string
  } | null>(null)
  const formRef = useRef<HTMLFormElement>(null)
  const reviewed = grantsToReview(capabilities)

  const update = (next: FormValues) => {
    setValues(next)
    if (attempted) setErrors(validateTemplateForm(prompts, next))
  }
  const setEnv = (key: string, value: string) => {
    update({ ...values, env: { ...values.env, [key]: value } })
  }

  // Waits a frame so fields marked invalid by this submit can be found.
  const focusFirstInvalid = () => {
    requestAnimationFrame(() => {
      formRef.current
        ?.querySelector<HTMLElement>('[aria-invalid="true"]')
        ?.focus()
    })
  }

  // A rejected file can sit in the collapsed section, where nobody sees why.
  const revealRejectedFile = (message: string) => {
    const hit = prompts.find(
      (p) => p.type === 'file' && isSizeError(message, p.key),
    )
    if (!hit) return
    if (groups.optional.includes(hit)) setOptionalOpen(true)
    requestAnimationFrame(() => {
      document.getElementById(`template-env-${hit.key}`)?.focus()
    })
  }

  const submit = () => {
    const found = validateTemplateForm(prompts, values)
    setAttempted(true)
    setErrors(found)
    if (Object.keys(found).length > 0) {
      if (found.name !== undefined) setOptionalOpen(true)
      focusFirstInvalid()
      return
    }
    if (reviewed.length > 0) {
      setReviewOpen(true)
      return
    }
    runInstall()
  }

  const runInstall = () => {
    setReviewOpen(false)
    const since = new Date().toISOString()
    install.mutate(
      {
        ...buildInstallPayload(values),
        ...(allowMismatch ? { allow_platform_mismatch: true } : {}),
      },
      {
        onError: (err) => {
          revealRejectedFile(err.message)
        },
        onSuccess: (res) => {
          draft.clearOnSuccess()
          void recordRecentTemplate(queryClient, manifest.id)
          toast.add({
            title: t('form.success', { app: res.app_id }),
            type: 'success',
          })
          for (const notice of res.notices ?? []) {
            if (notice.level === 'warning') {
              toast.add({ title: notice.message, type: 'warning' })
            }
          }
          const first = landingService(res)
          // A web app keeps the form open until its first answer is shown.
          const asks = !!first && (!!first.port || !!first.domains?.length)
          if (first && asks) setInstalled({ name: first.name, since })
          // Host warnings stay on screen until the user moves on.
          if (first && !asks && !res.host_warnings?.length) {
            void navigate({
              to: '/apps/$name/services',
              params: { name: first.name },
              search: { installed: res.app_id },
            })
          }
        },
      },
    )
  }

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

  // Shown at the field the error names, not only in the bottom alert.
  const apiMessage = install.isError ? install.error.message : ''
  const block =
    install.error instanceof ApiError
      ? classifyInstallBlock(install.error.status, apiMessage)
      : null
  const fileSizeError = (key: string): string | undefined =>
    isSizeError(apiMessage, key) ? apiMessage : undefined
  const domains = manifest.domains ?? []
  const optionalCount = groups.optional.length + 1
  const nameError = errors.name !== undefined
  const customHosts = Object.values(values.domains).filter((h) => h)
  const summary = t('form.summary', {
    name: manifest.name,
    app: values.name || appSlug(manifest.id, manifest.name),
    address:
      values.customDomain && customHosts.length > 0
        ? customHosts.join(', ')
        : t('form.summaryAuto'),
    generated: groups.generated.length,
  })

  return (
    <form
      ref={formRef}
      noValidate
      className="space-y-5 rounded-xl border border-border bg-card p-4 sm:p-5"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <DraftBanner draft={draft} />
      <div className="space-y-1">
        <h2 className="text-base font-semibold text-foreground">
          {t('form.title')}
        </h2>
        <p className="text-sm text-muted-foreground">
          {groups.required.length > 0
            ? t('form.descriptionRequired')
            : t('form.descriptionNone')}
        </p>
      </div>

      {groups.required.map((p) => (
        <EnvField
          key={p.key}
          prompt={p}
          value={values.env[p.key] ?? ''}
          error={errors[`env:${p.key}`]}
          sizeError={fileSizeError(p.key)}
          onChange={(v) => {
            setEnv(p.key, v)
          }}
        />
      ))}

      {groups.generated.length > 0 ? (
        <section className="space-y-3" aria-labelledby="template-generated">
          <h3
            id="template-generated"
            className="text-sm font-medium text-foreground"
          >
            {t('form.generated.title')}
          </h3>
          {groups.generated.map((p) => (
            <TemplateGeneratedField
              key={p.key}
              prompt={p}
              value={values.env[p.key] ?? ''}
              onChange={(v) => {
                setEnv(p.key, v)
              }}
            />
          ))}
        </section>
      ) : null}

      <ProjectSelectField
        idPrefix="template"
        projects={projects}
        value={values.project || NO_PROJECT_VALUE}
        onValueChange={(v) => {
          update({ ...values, project: resolveSubmittedProjectId(v) ?? '' })
        }}
      />

      <section className="space-y-3" aria-labelledby="template-domain">
        <h3
          id="template-domain"
          className="text-sm font-medium text-foreground"
        >
          {t('form.domain.title')}
        </h3>
        <div className="flex items-start gap-3">
          <Switch
            id="template-custom-domain"
            checked={values.customDomain}
            disabled={domains.length === 0}
            onCheckedChange={(checked) => {
              update({ ...values, customDomain: checked })
            }}
            aria-label={t('form.domain.custom')}
          />
          <label
            htmlFor="template-custom-domain"
            className="min-w-0 text-sm text-muted-foreground"
          >
            <span className="block font-medium text-foreground">
              {values.customDomain
                ? t('form.domain.custom')
                : t('form.domain.auto')}
            </span>
            {domains.length === 0
              ? t('form.domain.none')
              : values.customDomain
                ? t('form.domain.customHint')
                : t('form.domain.autoHint')}
          </label>
        </div>
        {values.customDomain
          ? domains.map((d) => {
              const id = `template-domain-${d.service}`
              const error = errors[`domain:${d.service}`]
              return (
                <Field key={d.service}>
                  <FieldLabel htmlFor={id}>
                    {t('form.domain.label', {
                      service: d.service,
                      port: d.port,
                    })}
                  </FieldLabel>
                  <Input
                    id={id}
                    placeholder={t('form.domain.placeholder')}
                    aria-invalid={!!error}
                    value={values.domains[d.service] ?? ''}
                    onChange={(e) => {
                      update({
                        ...values,
                        domains: {
                          ...values.domains,
                          [d.service]: e.target.value.trim().toLowerCase(),
                        },
                      })
                    }}
                  />
                  {error ? (
                    <FieldError>{t('form.errors.domain')}</FieldError>
                  ) : (
                    <FieldHint>
                      {d.description ?? t('form.domain.hint')}
                    </FieldHint>
                  )}
                </Field>
              )
            })
          : null}
      </section>

      <section className="space-y-3">
        <button
          type="button"
          aria-expanded={optionalOpen}
          aria-controls="template-optional"
          className="flex w-full items-center gap-1.5 rounded-md text-left text-sm font-medium text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
          onClick={() => {
            setOptionalOpen(!optionalOpen)
          }}
        >
          {optionalOpen ? (
            <ChevronDownGlassIcon className="size-5" aria-hidden="true" />
          ) : (
            <ChevronRightGlassIcon className="size-5" aria-hidden="true" />
          )}
          {t('form.optional.title')}
          <span className="font-normal text-muted-foreground">
            {t('form.optional.count', { count: optionalCount })}
          </span>
        </button>
        <div
          id="template-optional"
          hidden={!optionalOpen}
          className="min-w-0 space-y-4"
        >
          <Field>
            <FieldLabel htmlFor="template-install-name">
              {t('form.name.label')}
            </FieldLabel>
            <Input
              id="template-install-name"
              placeholder={appSlug(manifest.id, manifest.name)}
              aria-invalid={nameError}
              value={values.name}
              onChange={(e) => {
                update({ ...values, name: e.target.value })
              }}
            />
            {nameError ? (
              <FieldError>{t('form.errors.name')}</FieldError>
            ) : (
              <FieldHint>{t('form.name.hint')}</FieldHint>
            )}
          </Field>
          {groups.optional.map((p) => (
            <EnvField
              key={p.key}
              prompt={p}
              sizeError={fileSizeError(p.key)}
              value={values.env[p.key] ?? ''}
              onChange={(v) => {
                setEnv(p.key, v)
              }}
            />
          ))}
        </div>
      </section>

      {database ? (
        <ManagedDatabaseField
          database={database}
          enabled={values.managedDatabase ?? false}
          name={values.databaseName ?? ''}
          onChange={(managedDatabase, databaseName) => {
            update({ ...values, managedDatabase, databaseName })
          }}
        />
      ) : null}

      {access?.kind === 'first_visitor' || access?.kind === 'default' ? (
        <TemplateHoldField
          hold={!values.openBeforeSetup}
          onChange={(hold) => {
            update({ ...values, openBeforeSetup: !hold })
          }}
        />
      ) : null}
      {mail ? (
        <TemplateMailField
          providerId={values.mailProvider ?? ''}
          from={values.mailFrom ?? ''}
          onChange={(mailProvider, mailFrom) => {
            update({ ...values, mailProvider, mailFrom })
          }}
        />
      ) : null}

      <NodeTargetChip target={target} />
      <NodePicker
        id="template-install-node"
        value={values.node ?? ''}
        onChange={(node) => {
          update({ ...values, node })
        }}
      />

      <TemplateHardwareNotice
        templateId={manifest.id}
        node={values.node ?? ''}
        onNode={(node) => {
          update({ ...values, node })
        }}
      />

      {block ? (
        <TemplateInstallBlock
          block={block}
          message={apiMessage}
          allowMismatch={allowMismatch}
          onAllowMismatch={setAllowMismatch}
        />
      ) : isHeld(install.error) ? (
        <PendingApprovalNotice />
      ) : install.isError &&
        !prompts.some((p) => p.type === 'file' && fileSizeError(p.key)) ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>
            {install.error.message}
            <NodeFullHint error={install.error} />
          </AlertDescription>
        </Alert>
      ) : null}
      {attempted && Object.keys(errors).length > 0 ? (
        <p role="alert" className="text-sm text-destructive">
          {t('form.errors.summary', { count: Object.keys(errors).length })}
        </p>
      ) : null}

      {hostWarnings.length ? (
        <HostWarnings warnings={hostWarnings} onContinue={openApp} />
      ) : null}

      {installed ? (
        <FirstAnswerStatus
          name={installed.name}
          since={installed.since}
          onOpen={hostWarnings.length ? undefined : openApp}
        />
      ) : null}

      <div className="flex flex-wrap items-center gap-3 border-t border-border pt-4">
        <p
          className="min-w-0 flex-1 basis-56 text-sm text-muted-foreground"
          aria-live="polite"
        >
          {summary}
        </p>
        <Button
          type="submit"
          disabled={
            install.isPending ||
            target.status === 'loading' ||
            installed !== null ||
            hostWarnings.length > 0
          }
        >
          <RocketGlassIcon size="1.4em" aria-hidden="true" />
          {install.isPending ? t('form.deploying') : t('form.deploy')}
        </Button>
      </div>
      <TemplateGrantDialog
        grants={reviewed}
        open={reviewOpen}
        pending={install.isPending}
        onOpenChange={setReviewOpen}
        onConfirm={runInstall}
      />
    </form>
  )
}
