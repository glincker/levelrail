import { isHeld } from '../lib/heldAction'
import { PendingApprovalNotice } from './PendingApprovalNotice'
import { useEffect, useMemo, useState, useId } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { WhyDisabled } from './WhyDisabled'
import {
  ArrowLeftGlassIcon,
  CircleCheckGlassIcon,
  ExternalLinkGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { ModalFooter } from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { Field, FieldError, FieldHint, FieldLabel } from '@/components/ui/field'
import { formatBytes } from '../lib/format'
import { RamFitBadge } from './RamFitBadge'
import { ServiceTemplateGrid } from './ServiceTemplateGrid'
import { TemplateDescription } from './templates/TemplateDescription'
import {
  DeployNotices,
  TemplateDeployResult,
} from './templates/TemplateDeployResult'
import { TemplateRequirementsCard } from './templates/TemplateRequirementsCard'
import { needsAcknowledgement } from '../lib/templateRequirements'
import {
  useFileUnderProject,
  useNamedTemplateDeploy,
} from '../hooks/useDeployTemplateNow'
import { TemplateNameDialog } from './templates/TemplateNameDialog'
import { CreateProjectSelect } from './projects/CreateProjectSelect'
import { useDeployCompose } from '../queries/compose'
import { useComposeStack } from '../queries/composeStack'
import { useDebouncedValue } from '../hooks/useDebouncedValue'
import { ComposeNameTakenNotice } from './ComposeNameTakenNotice'
import { findGeneratedNames, findSecretPrompts } from '../lib/composeVariables'
import { appNameProblem, isAppName } from '../lib/appName'
import { AppNameHint } from './AppNameHint'
import { TemplateComposeVariables } from './templates/TemplateComposeVariables'
import {
  useServiceTemplate,
  type ServiceTemplateListItem,
} from '../queries/serviceTemplates'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Same app-name shape CreateComposeFields validates against
// (validateAppResource, internal/api/apps.go).
const deployTemplateSchema = z.object({
  name: z
    .string()
    .trim()
    .min(1, 'Name is required')
    // AppNameHint shows the reason, so the issue needs no message of its own.
    .refine((name) => name === '' || appNameProblem(name) === null),
  compose: z.string().trim().min(1, 'A compose.yaml body is required'),
})

type FormInput = z.input<typeof deployTemplateSchema>
type FormOutput = z.output<typeof deployTemplateSchema>

// A 400 naming unset variables reads as a prompt to fill, not a raw server line.
function composeErrorText(
  error: Error,
  t: (key: string, opts?: Record<string, string>) => string,
): string {
  const m = /required variable\(s\) not set: (.+)$/.exec(error.message)
  return m ? t('wizard.variables.missing', { keys: m[1] ?? '' }) : error.message
}

const NAME_CHECK_MS = 400

const DEFAULT_VALUES: FormInput = { name: '', compose: '' }

// The "Browse templates" step 2 path CreateResourceWizard adds: a
// searchable grid over GET /api/v1/service-templates
// (queries/serviceTemplates.ts, internal/catalog's curated catalog, ADR
// 015), and once a template is picked, a preview/confirm step that
// fetches its full compose body from GET /api/v1/service-templates/{id}
// and pre-fills the exact same deploy form CreateComposeFields already
// owns: same useDeployCompose() mutation, same POST
// /api/v1/apps/{name}/compose request, same per-service results panel on
// success. Each card also has its own "Deploy now" action
// (handleDeployNow): a template with no required, default-less secret
// only asks for a name (TemplateNameDialog); one that needs configuration
// falls back to this same preview/confirm step.
export function BrowseTemplatesFields({
  open,
  onCreated,
  initialTemplateId,
  onViewChange,
  categories,
}: {
  /** The owning dialog's own open state, used only to reset this
   *  component's local state on close. See CreateAppFields's identical
   *  prop for the full reasoning. */
  open: boolean
  /** Called once the operator dismisses the results panel, matching
   *  CreateComposeFields' own onCreated timing. */
  onCreated: () => void
  /** Skips the grid and opens straight to this template's preview/
   *  configure step, for a caller (the /templates/$id detail page's
   *  "Configure and deploy" button) that already knows which template it
   *  wants. Undefined keeps the normal grid-first behavior. */
  initialTemplateId?: string
  /** Reports which of this component's own two views is showing, so the
   *  owning wizard can widen its fullscreen layout for the wide catalog
   *  grid without also widening the narrow configure-form/results view. */
  onViewChange?: (view: 'grid' | 'detail') => void
  /** Narrows the grid to these catalog categories (a picked goal). */
  categories?: readonly string[]
}) {
  // Not reset via the `open` effect below: CreateResourceWizard's own
  // step-2 branch unmounts this component entirely when the dialog
  // closes (`selected` goes back to null), so a fresh open already gets
  // fresh useState calls here, the same reasoning CreateAppFields' own
  // showAdvanced state gives. Only react-hook-form/mutation state needs
  // the effect, since base-ui's Dialog keeps content mounted through its
  // own closing animation (see CreateAppFields' `open` prop doc comment).
  const [templateId, setTemplateId] = useState<string | null>(
    initialTemplateId ?? null,
  )
  const templateDetail = useServiceTemplate(templateId ?? '')
  const { t } = useTranslation('templates')
  const [acknowledged, setAcknowledged] = useState(false)
  const [promptValues, setPromptValues] = useState<Record<string, string>>({})
  const formId = useId()
  const deployCompose = useDeployCompose()
  const [projectId, setProjectId] = useState<string>()
  const fileUnder = useFileUnderProject()
  const namedDeploy = useNamedTemplateDeploy(projectId)

  const { register, handleSubmit, formState, reset, setValue, watch } = useForm<
    FormInput,
    unknown,
    FormOutput
  >({
    resolver: zodResolver(deployTemplateSchema),
    defaultValues: DEFAULT_VALUES,
  })

  useEffect(() => {
    if (!open) {
      reset(DEFAULT_VALUES)
      deployCompose.reset()
    }
    // Only reacting to the dialog's open transition, not to reset/
    // deployCompose identity churn on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  useEffect(() => {
    onViewChange?.(templateId || deployCompose.isSuccess ? 'detail' : 'grid')
    // Only reacting to the two states that actually change which view
    // renders below, not to onViewChange identity churn on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [templateId, deployCompose.isSuccess])

  useEffect(() => {
    if (templateDetail.data) {
      setValue('name', templateDetail.data.id, { shouldValidate: true })
      setValue('compose', templateDetail.data.compose, {
        shouldValidate: true,
      })
    }
    // Only reacting to a freshly fetched template, not to setValue
    // identity churn on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [templateDetail.data])

  const typedName = useDebouncedValue(watch('name').trim(), NAME_CHECK_MS)
  const existing = useComposeStack(
    open && templateId && isAppName(typedName) ? typedName : undefined,
  )
  const taken =
    existing.data && typedName === watch('name').trim()
      ? existing.data
      : undefined

  const onSubmit = handleSubmit((values) => {
    if (taken) return
    const prompts = findSecretPrompts(values.compose)
    const env: Record<string, string> = {}
    for (const p of prompts) env[p.key] = promptValues[p.key] ?? ''
    deployCompose.mutate(
      {
        name: values.name.trim(),
        composeYaml: values.compose,
        env: prompts.length > 0 ? env : undefined,
        templateId: templateId ?? undefined,
        createOnly: true,
      },
      {
        onSuccess: (result) => {
          if (projectId) void fileUnder(result, projectId)
        },
      },
    )
  })

  const composeText = watch('compose')
  const composePrompts = useMemo(
    () => findSecretPrompts(composeText),
    [composeText],
  )
  const composeGenerated = useMemo(
    () => findGeneratedNames(composeText),
    [composeText],
  )

  function backToGrid() {
    setAcknowledged(false)
    setPromptValues({})
    setTemplateId(null)
    deployCompose.reset()
  }

  // A required secret needs the full form, never an empty or fake value.
  function handleDeployNow(template: ServiceTemplateListItem) {
    if (template.requires_configuration) {
      setTemplateId(template.id)
      return
    }
    namedDeploy.ask(template)
  }

  if (deployCompose.isSuccess) {
    const { app_id: appId, services, notices } = deployCompose.data
    return (
      <div className="space-y-4">
        <Alert>
          <CircleCheckGlassIcon
            size="1.4em"
            className="text-green-600 dark:text-green-400"
          />
          <AlertDescription>
            {t('wizard.deployedUnder', { count: services.length, app: appId })}
          </AlertDescription>
        </Alert>
        <DeployNotices notices={notices} />
        <ul className="space-y-2">
          {services.map((service) => (
            <li
              key={service.name}
              className="flex items-center justify-between gap-3 rounded-lg border border-border bg-card p-2.5"
            >
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <TruncatedText
                    as="span"
                    text={service.name}
                    className="truncate text-sm font-medium text-foreground"
                  />
                  <Badge variant="success">{t('wizard.created')}</Badge>
                </div>
                <TruncatedText
                  as="p"
                  text={service.image}
                  className="truncate text-xs text-muted-foreground"
                />
              </div>
              <Button
                type="button"
                size="sm"
                variant="outline"
                render={
                  <Link
                    to="/apps/$name"
                    params={{ name: service.name }}
                    onClick={onCreated}
                  />
                }
                nativeButton={false}
              >
                {t('wizard.view')}
              </Button>
            </li>
          ))}
        </ul>
        <ModalFooter>
          <Button type="button" onClick={onCreated}>
            {t('wizard.done')}
          </Button>
        </ModalFooter>
      </div>
    )
  }

  if (templateId) {
    return (
      <div className="space-y-4">
        <Button type="button" variant="ghost" size="sm" onClick={backToGrid}>
          <ArrowLeftGlassIcon size="1.4em" />
          {t('wizard.back')}
        </Button>
        {templateDetail.isLoading ? (
          <div className="space-y-3">
            <Skeleton className="h-9 w-full" />
            <Skeleton className="h-48 w-full" />
          </div>
        ) : templateDetail.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{templateDetail.error.message}</AlertDescription>
          </Alert>
        ) : templateDetail.data ? (
          <form
            id={formId}
            onSubmit={(e) => {
              void onSubmit(e)
            }}
            className="space-y-4"
          >
            <div className="space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                <span className="min-w-0 text-sm font-medium break-words text-foreground">
                  {templateDetail.data.name}
                </span>
                <Badge variant="outline">{templateDetail.data.category}</Badge>
                {!!templateDetail.data.recommended_memory_bytes && (
                  <>
                    <Badge variant="muted">
                      ~
                      {formatBytes(
                        templateDetail.data.recommended_memory_bytes,
                      )}{' '}
                      {t('wizard.ramRecommended')}
                    </Badge>
                    <RamFitBadge
                      recommendedMemoryBytes={
                        templateDetail.data.recommended_memory_bytes
                      }
                    />
                  </>
                )}
              </div>
              <p className="text-xs text-muted-foreground">
                {templateDetail.data.slogan}
              </p>
              <TemplateDescription
                description={templateDetail.data.description}
                slogan={templateDetail.data.slogan}
              />
              {templateDetail.data.documentation_url ? (
                <a
                  href={templateDetail.data.documentation_url}
                  target="_blank"
                  rel="noreferrer noopener"
                  className="inline-flex items-center gap-1 text-xs text-primary underline underline-offset-4"
                >
                  {t('wizard.documentation')}
                  <ExternalLinkGlassIcon
                    className="size-4.5"
                    aria-hidden="true"
                  />
                </a>
              ) : null}
            </div>

            <TemplateRequirementsCard
              requirements={templateDetail.data.requirements}
              acknowledged={acknowledged}
              onAcknowledgedChange={setAcknowledged}
            />

            <Field>
              <FieldLabel htmlFor="template-app-name">
                {t('wizard.name')}
              </FieldLabel>
              <Input
                id="template-app-name"
                placeholder={t('wizard.namePlaceholder')}
                {...register('name')}
              />
              <FieldHint>{t('wizard.nameHint')}</FieldHint>
              <AppNameHint
                value={watch('name')}
                onUse={(name) => {
                  setValue('name', name, { shouldValidate: true })
                }}
              />
              {appNameProblem(watch('name')) ? null : (
                <FieldError errors={[formState.errors.name]} />
              )}
              {taken ? (
                <ComposeNameTakenNotice
                  blocked
                  name={typedName}
                  services={taken.services.length}
                  onUse={(name) => {
                    setValue('name', name, { shouldValidate: true })
                  }}
                />
              ) : null}
            </Field>

            <CreateProjectSelect
              id="template-app-project"
              value={projectId}
              onChange={setProjectId}
            />

            <TemplateComposeVariables
              prompts={composePrompts}
              generated={composeGenerated}
              values={promptValues}
              onChange={(key, value) =>
                setPromptValues((prev) => ({ ...prev, [key]: value }))
              }
            />

            <Field>
              <FieldLabel htmlFor="template-compose">compose.yaml</FieldLabel>
              <Textarea
                id="template-compose"
                className="min-h-48 font-mono text-xs"
                spellCheck={false}
                {...register('compose')}
              />
              <FieldHint>{t('wizard.composeHint')}</FieldHint>
              <FieldError errors={[formState.errors.compose]} />
            </Field>

            {isHeld(deployCompose.error) ? (
              <PendingApprovalNotice />
            ) : deployCompose.isError ? (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertDescription>
                  {composeErrorText(deployCompose.error, t)}
                </AlertDescription>
              </Alert>
            ) : null}

            <ModalFooter
              status={
                <WhyDisabled
                  reasons={[
                    composePrompts.some((p) => !promptValues[p.key]) &&
                      'values',
                    needsAcknowledgement(templateDetail.data.requirements) &&
                      !acknowledged &&
                      'acknowledge',
                  ]}
                />
              }
            >
              <Button
                type="submit"
                form={formId}
                disabled={
                  deployCompose.isPending ||
                  !!taken ||
                  composePrompts.some((p) => !promptValues[p.key]) ||
                  (needsAcknowledgement(templateDetail.data.requirements) &&
                    !acknowledged)
                }
              >
                {deployCompose.isPending
                  ? t('wizard.deploying')
                  : t('wizard.deploy')}
              </Button>
            </ModalFooter>
          </form>
        ) : null}
      </div>
    )
  }

  // No independent scroll region: the owning DialogContent is the single
  // scroll owner (dialog.tsx). A fixed max-h box here used to clip
  // whichever category header landed just above it.
  return (
    <>
      <CreateProjectSelect
        id="template-grid-project"
        value={projectId}
        onChange={setProjectId}
      />
      <ServiceTemplateGrid
        onSelect={setTemplateId}
        categories={categories}
        onDeployNow={handleDeployNow}
        deployingId={namedDeploy.pendingId}
      />
      <TemplateNameDialog deploy={namedDeploy} />
      <TemplateDeployResult
        result={namedDeploy.deployed?.response ?? null}
        templateId={namedDeploy.deployed?.templateId}
        onClose={() => {
          namedDeploy.clearDeployed()
          onCreated()
        }}
      />
    </>
  )
}
