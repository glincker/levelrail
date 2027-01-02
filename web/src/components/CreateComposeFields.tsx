import { isHeld } from '../lib/heldAction'
import { useTextFilePick } from '../hooks/useTextFilePick'
import { PendingApprovalNotice } from './PendingApprovalNotice'
import { useEffect, useRef, useState, useId } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { Link } from '@tanstack/react-router'
import {
  CircleCheckGlassIcon,
  InfoGlassIcon,
  ShieldAlertGlassIcon,
  TriangleAlertGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { ModalFooter } from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Field, FieldError, FieldHint, FieldLabel } from '@/components/ui/field'
import {
  MissingVariablesError,
  useDeployCompose,
  type ComposeMissingVariable,
} from '../queries/compose'
import { useComposeStack } from '../queries/composeStack'
import { useDebouncedValue } from '../hooks/useDebouncedValue'
import { ComposeMissingVariables } from './ComposeMissingVariables'
import { ComposeNameTakenNotice } from './ComposeNameTakenNotice'
import { useFormDraft } from '../hooks/useFormDraft'
import { useIsRoot } from '../hooks/useIsRoot'
import { DraftRestoredNotice } from './DraftRestoredNotice'
import { PublishedPortError } from './PublishedPortError'
import { NodePicker } from './NodePicker'
import { NodeTargetChip } from './NodeTargetChip'
import { useNodeParam } from '../hooks/useNodeParam'
import { ComposePreviewPanel } from './ComposePreviewPanel'
import { useComposeCheck } from '../hooks/useComposeCheck'
import type { PortChoice } from '../types/composeChoices'
import { TemplateDeployProgress } from './templates/TemplateDeployProgress'
import { useTranslation } from 'react-i18next'
import i18n from 'i18next'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { defaultCreateProject } from '../lib/createProject'
import { appNameProblem, isAppName } from '../lib/appName'
import { AppNameHint } from './AppNameHint'

const createComposeSchema = z.object({
  name: z
    .string()
    .trim()
    .min(1, { error: () => i18n.t('compose:fields.nameRequired') })
    // AppNameHint shows the reason, so the issue needs no message of its own.
    .refine((name) => name === '' || appNameProblem(name) === null),
  compose: z
    .string()
    .trim()
    .min(1, { error: () => i18n.t('compose:fields.bodyRequired') }),
})

const NAME_CHECK_MS = 400

type FormInput = z.input<typeof createComposeSchema>
type FormOutput = z.output<typeof createComposeSchema>

const DEFAULT_VALUES: FormInput = { name: '', compose: '' }

const COMPOSE_PLACEHOLDER = `services:
  web:
    image: nginx:latest
    ports:
      - "80:80"`

// BindMountHelper builds one volumes: line for a bind mount (an absolute
// host path, not a Docker-managed named volume) and hands it to onInsert
// to append into the compose textarea, since this form otherwise has no
// structured place to put one: compose.yaml itself stays a single raw-
// text field (CreateComposeFields' own doc comment), so this is a
// generator for a line the operator pastes under the right service's
// volumes: list, not a field that submits on its own.
//
// Root-gated client-side via useIsRoot, mirroring routes/settings/
// users.tsx's own create-user/invite trigger gating: the real boundary
// is server-side (internal/api/apps_compose.go's handleDeployCompose
// requires AbilityRoot whenever the parsed compose body carries a bind
// mount, 403 otherwise), this only avoids showing a control that would
// just come back rejected for a non-root caller.
function BindMountHelper({ onInsert }: { onInsert: (line: string) => void }) {
  const { t } = useTranslation('compose')
  const isRoot = useIsRoot()
  const [hostPath, setHostPath] = useState('')
  const [containerPath, setContainerPath] = useState('')
  const [readOnly, setReadOnly] = useState(false)

  if (!isRoot) {
    return <FieldHint>{t('bindMount.needsRoot')}</FieldHint>
  }

  const canInsert = hostPath.startsWith('/') && containerPath.startsWith('/')

  function handleInsert() {
    if (!canInsert) return
    onInsert(`      - "${hostPath}:${containerPath}${readOnly ? ':ro' : ''}"`)
    setHostPath('')
    setContainerPath('')
    setReadOnly(false)
  }

  return (
    <div className="space-y-3 rounded-lg border border-border p-3">
      <div className="flex items-center gap-2">
        <ShieldAlertGlassIcon
          className="size-5 text-amber-600 dark:text-amber-400"
          aria-hidden="true"
        />
        <p className="text-sm font-medium text-foreground">
          {t('bindMount.title')}
        </p>
      </div>
      <Alert variant="destructive">
        <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
        <AlertDescription>{t('bindMount.warning')}</AlertDescription>
      </Alert>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="bind-mount-host-path">
            {t('bindMount.hostPath')}
          </FieldLabel>
          <Input
            autoCapitalize="off"
            autoCorrect="off"
            spellCheck={false}
            id="bind-mount-host-path"
            placeholder="/srv/myapp/data"
            value={hostPath}
            onChange={(e) => {
              setHostPath(e.target.value)
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="bind-mount-container-path">
            {t('bindMount.containerPath')}
          </FieldLabel>
          <Input
            autoCapitalize="off"
            autoCorrect="off"
            spellCheck={false}
            id="bind-mount-container-path"
            placeholder="/data"
            value={containerPath}
            onChange={(e) => {
              setContainerPath(e.target.value)
            }}
          />
        </Field>
      </div>
      <Field orientation="horizontal">
        <Checkbox
          id="bind-mount-read-only"
          checked={readOnly}
          onCheckedChange={(checked) => {
            setReadOnly(checked === true)
          }}
        />
        <FieldLabel htmlFor="bind-mount-read-only">
          {t('bindMount.readOnly')}
        </FieldLabel>
      </Field>
      <div className="flex items-center gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={!canInsert}
          onClick={handleInsert}
        >
          {t('bindMount.insert')}
        </Button>
        {!canInsert && (hostPath || containerPath) ? (
          <span className="text-xs text-muted-foreground">
            {t('bindMount.absolute')}
          </span>
        ) : null}
      </div>
    </div>
  )
}

// PullPolicyHelper generates a "pull_policy: always" line for whichever
// service the operator names, the same "generate a line, don't parse or
// rewrite the YAML" shape BindMountHelper above uses: compose.yaml stays
// a single raw-text field (CreateComposeFields' own doc comment), so
// this is a paste helper, not structured per-service editing.
function PullPolicyHelper({ onInsert }: { onInsert: (line: string) => void }) {
  const { t } = useTranslation('compose')
  return (
    <FieldHint>
      {t('pullPolicy.before')}{' '}
      <button
        type="button"
        className="font-mono text-primary underline underline-offset-2"
        onClick={() => {
          onInsert('    pull_policy: always')
        }}
      >
        pull_policy: always
      </button>{' '}
      {t('pullPolicy.after')}
    </FieldHint>
  )
}

// The "Docker Compose" step 2 path CreateResourceWizard adds: name plus
// a raw compose.yaml body, POSTed as-is to
// POST /api/v1/apps/{name}/compose (handleDeployCompose,
// queries/compose.ts's own doc comment covers why that's a raw-text
// body, not JSON). Unlike CreateAppFields/CreateAppFromGitFields, a
// successful submit doesn't just close the dialog: it swaps the form
// for a results panel listing every service the compose file fanned
// out into, since a compose deploy can create several apps at once and
// a plain "created" toast would hide that.
export function CreateComposeFields({
  open,
  onCreated,
  nodeParam,
}: {
  /** Raw `node` link param; validated here, an explicit picker choice wins. */
  nodeParam?: string
  /** The owning dialog's own open state, used only to reset this
   *  form's local state on close. See CreateAppFields's identical prop
   *  for the full reasoning. */
  open: boolean
  /** Called once the operator dismisses the results panel (the "Done"
   *  button below), not immediately on a successful deploy: the results
   *  panel is the whole point of this component, so it stays visible
   *  until the operator is done reading it. */
  onCreated: () => void
}) {
  const { t } = useTranslation('compose')
  const formId = useId()
  const deployCompose = useDeployCompose()
  const fileInputRef = useRef<HTMLInputElement>(null)
  const picker = useTextFilePick()
  const [missing, setMissing] = useState<ComposeMissingVariable[]>([])
  const [variables, setVariables] = useState<Record<string, string>>({})
  const [choices, setChoices] = useState<PortChoice[]>([])
  const target = useNodeParam(nodeParam)
  const [pickedNode, setNodeId] = useState<string | undefined>()
  const nodeId = pickedNode ?? (target.status === 'ready' ? target.node.id : '')
  const {
    register,
    handleSubmit,
    formState,
    reset,
    setValue,
    getValues,
    watch,
  } = useForm<FormInput, unknown, FormOutput>({
    resolver: zodResolver(createComposeSchema),
    defaultValues: DEFAULT_VALUES,
  })

  useEffect(() => {
    if (!open) {
      reset(DEFAULT_VALUES)
      deployCompose.reset()
      setMissing([])
      setVariables({})
      setChoices([])
    }
    // Only reacting to the dialog's open transition, not to reset/
    // deployCompose identity churn on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  // Neither field is secret: name is an app-group name, compose is the
  // pasted/uploaded YAML body itself, exactly what the operator would
  // otherwise lose to a refresh or crash mid-paste.
  const { restoredFromDraft, discardDraft, dismissDraftNotice, clearDraft } =
    useFormDraft({
      storageKey: 'app-create-compose-draft',
      open,
      watch,
      reset,
      defaultValues: DEFAULT_VALUES,
    })

  const typedName = useDebouncedValue(watch('name').trim(), NAME_CHECK_MS)
  const existing = useComposeStack(
    open && isAppName(typedName) ? typedName : undefined,
  )
  const taken =
    existing.data && typedName === watch('name').trim()
      ? existing.data
      : undefined
  const composeYaml = watch('compose')
  const { blocked } = useComposeCheck(composeYaml, choices, taken?.app_id)

  const onSubmit = handleSubmit((values) => {
    deployCompose.mutate(
      {
        name: values.name.trim(),
        composeYaml: values.compose,
        nodeId: nodeId || undefined,
        variables: missing.length > 0 ? variables : undefined,
        projectId: defaultCreateProject() || undefined,
        choices,
      },
      {
        onSuccess: clearDraft,
        onError: (err) => {
          if (!(err instanceof MissingVariablesError)) return
          // Keep earlier inputs on screen while the server asks for more.
          setMissing((prev) => [
            ...prev,
            ...err.missing.filter((m) => !prev.some((p) => p.name === m.name)),
          ])
        },
      },
    )
  })

  // handleInsertLine appends a generated line (BindMountHelper's or
  // PullPolicyHelper's own doc comment) to the end of whatever compose
  // YAML is already there, the same "no cursor-position tracking, just
  // append" approach handleFileChange takes for an uploaded file.
  function handleInsertLine(line: string) {
    const current = getValues('compose')
    const separator = current && !current.endsWith('\n') ? '\n' : ''
    setValue('compose', current + separator + line + '\n', {
      shouldValidate: true,
    })
  }

  function handleFileChange(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    void picker.read(file).then((text) => {
      if (text !== null) setValue('compose', text, { shouldValidate: true })
    })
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
            {t('created.summary', { count: services.length, app: appId })}
          </AlertDescription>
        </Alert>
        <TemplateDeployProgress appId={appId} onNavigate={onCreated} />
        {notices?.map((notice, i) => (
          <Alert key={i}>
            {notice.level === 'warning' ? (
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
            ) : (
              <InfoGlassIcon className="text-tone-info" size="1.4em" />
            )}
            <AlertDescription>{notice.message}</AlertDescription>
          </Alert>
        ))}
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
                  {service.replicas > 1 ? (
                    <Badge variant="outline">
                      {t('fields.replicas', { count: service.replicas })}
                    </Badge>
                  ) : null}
                  {service.pull_policy === 'always' ? (
                    <Badge variant="outline">{t('fields.alwaysPulls')}</Badge>
                  ) : null}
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
                {t('fields.view')}
              </Button>
            </li>
          ))}
        </ul>
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onCreated}>
            {t('created.done')}
          </Button>
          {services[0] ? (
            <Button
              type="button"
              render={
                <Link
                  to="/apps/$name/services"
                  params={{ name: services[0].name }}
                  onClick={onCreated}
                />
              }
              nativeButton={false}
            >
              {t('stack.open')}
            </Button>
          ) : null}
        </ModalFooter>
      </div>
    )
  }

  return (
    <form
      id={formId}
      onSubmit={(e) => {
        void onSubmit(e)
      }}
      className="space-y-4"
    >
      {restoredFromDraft ? (
        <DraftRestoredNotice
          onDiscard={discardDraft}
          onDismiss={dismissDraftNotice}
        />
      ) : null}

      <Field>
        <FieldLabel htmlFor="compose-app-name">{t('fields.name')}</FieldLabel>
        <Input
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          id="compose-app-name"
          placeholder={t('fields.namePlaceholder')}
          {...register('name')}
        />
        <FieldHint>{t('fields.nameHint')}</FieldHint>
        <AppNameHint
          value={watch('name')}
          onUse={(name) => {
            setValue('name', name, { shouldValidate: true })
          }}
        />
        {appNameProblem(watch('name')) ? null : (
          <FieldError errors={[formState.errors.name]} />
        )}
      </Field>
      {taken ? (
        <ComposeNameTakenNotice
          name={typedName}
          services={taken.services.length}
          onUse={(next) => {
            setValue('name', next, { shouldValidate: true })
          }}
        />
      ) : null}

      <NodeTargetChip target={target} />
      <NodePicker id="compose-node" value={nodeId} onChange={setNodeId} />

      <Field>
        <div className="flex items-center justify-between">
          <FieldLabel htmlFor="compose-yaml">compose.yaml</FieldLabel>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              fileInputRef.current?.click()
            }}
          >
            <UploadGlassIcon size="1.4em" />
            {t('fields.uploadFile')}
          </Button>
          <input
            ref={fileInputRef}
            type="file"
            accept=".yaml,.yml,text/yaml"
            className="hidden"
            onChange={handleFileChange}
          />
        </div>
        <Textarea
          autoCapitalize="off"
          autoCorrect="off"
          id="compose-yaml"
          className="min-h-48 font-mono text-xs"
          placeholder={COMPOSE_PLACEHOLDER}
          spellCheck={false}
          {...register('compose')}
        />
        <FieldError errors={[formState.errors.compose]} />
        {picker.error ? <FieldHint>{picker.error}</FieldHint> : null}
      </Field>

      <ComposePreviewPanel
        composeYaml={composeYaml}
        app={taken?.app_id}
        choices={choices}
        onChoicesChange={setChoices}
        onComposeChange={(next) => {
          setValue('compose', next, { shouldValidate: true })
        }}
      />

      <BindMountHelper onInsert={handleInsertLine} />
      <PullPolicyHelper onInsert={handleInsertLine} />

      <ComposeMissingVariables
        missing={missing}
        values={variables}
        onChange={(name, value) => {
          setVariables((prev) => ({ ...prev, [name]: value }))
        }}
      />

      {isHeld(deployCompose.error) ? (
        <PendingApprovalNotice />
      ) : deployCompose.isError &&
        !(deployCompose.error instanceof MissingVariablesError) ? (
        <PublishedPortError error={deployCompose.error} />
      ) : null}

      <ModalFooter>
        <Button
          type="submit"
          form={formId}
          disabled={
            deployCompose.isPending || target.status === 'loading' || blocked
          }
        >
          {deployCompose.isPending
            ? t('fields.deploying')
            : taken
              ? t('wizard.nameTaken.update')
              : t('fields.deploy')}
        </Button>
      </ModalFooter>
    </form>
  )
}
