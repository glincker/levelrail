import { LoadError } from '@/components/LoadError'
import { Summary } from '@/components/ui/summary'
import { useId, useState } from 'react'
import { useNavigate, Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import {
  ownerKey,
  parseOwnerKey,
  SCOPED_TEMPLATES,
  type PipelineOwner,
} from '../../lib/pipelineScope'
import { appListQueryOptions } from '../../queries/apps'
import { useSavePipeline } from '../../queries/pipelines'
import { usePipelineTemplate } from '../../queries/pipelineUx'
import {
  useCreateScopedPipeline,
  useStartScopedRun,
} from '../../queries/scopedPipelines'
import type { TemplatePick } from './TemplateCards'
import { pipelineNameProblem } from '../../lib/formChecks'
import { FieldProblem } from '../FieldProblem'

export interface ProjectOption {
  id: string
  name: string
}

export default function CreatePipelineDialog({
  pick,
  projects,
  canInstance,
  defaultOwner,
  onClose,
  onRun,
}: {
  pick: TemplatePick
  projects: ProjectOption[]
  canInstance: boolean
  defaultOwner?: PipelineOwner
  onClose: () => void
  onRun: (owner: PipelineOwner, runId: string) => void
}) {
  const formId = useId()
  const { t } = useTranslation('pipelines')
  const navigate = useNavigate()
  const scoped = pick.kind === 'scoped'
  const [name, setName] = useState(pick.id)
  const [target, setTarget] = useState('')
  const [yaml, setYaml] = useState(
    () => SCOPED_TEMPLATES.find((s) => s.id === pick.id)?.yaml ?? '',
  )
  const apps = useQuery({ ...appListQueryOptions(), enabled: !scoped })

  const options = scoped
    ? [
        ...projects.map((p) => ({
          value: ownerKey({ kind: 'project', id: p.id }),
          label: t('page.projectOption', { name: p.name }),
        })),
        ...(canInstance
          ? [{ value: 'instance', label: t('page.scope.instance') }]
          : []),
      ]
    : (apps.data ?? []).map((a) => ({ value: a.name, label: a.name }))
  const preferred = defaultOwner && ownerKey(defaultOwner)
  const chosen =
    target ||
    (options.some((o) => o.value === preferred) ? preferred : undefined) ||
    options[0]?.value ||
    ''

  const create = useCreateScopedPipeline()
  const start = useStartScopedRun()
  const fetchTemplate = usePipelineTemplate()
  const saveApp = useSavePipeline(chosen)
  const busy =
    create.isPending ||
    start.isPending ||
    fetchTemplate.isPending ||
    saveApp.isPending
  const error = create.error ?? fetchTemplate.error ?? saveApp.error
  const nameProblem = pipelineNameProblem(name)
  const ready = chosen !== '' && name !== '' && !nameProblem && !busy

  function createScoped(run: boolean) {
    const owner = parseOwnerKey(chosen)
    create.mutate(
      { owner, req: { name, yaml } },
      {
        onSuccess: (p) => {
          toast.add({
            title: t('templates.created', { name: p.name }),
            type: 'success',
          })
          if (!run) {
            onClose()
            return
          }
          start.mutate(
            { owner, name: p.name, req: {} },
            {
              onSuccess: (r) => onRun(owner, r.id),
              onSettled: onClose,
            },
          )
        },
      },
    )
  }

  function createApp() {
    fetchTemplate.mutate(pick.id, {
      onSuccess: (full) =>
        saveApp.mutate(
          { req: { name, yaml: full.yaml ?? '' } },
          {
            onSuccess: (p) => {
              onClose()
              void navigate({
                to: '/apps/$name/pipelines/$pipeline',
                params: { name: chosen, pipeline: p.name },
              })
            },
          },
        ),
    })
  }

  return (
    <ModalShell
      open={true}
      onOpenChange={(open) => (open ? undefined : onClose())}
      size="md"
      title={pick.title}
      subtitle={t(scoped ? 'page.createShared' : 'page.createApp')}
      focusBody
    >
      <div className="grid gap-4">
        <form
          id={formId}
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (!ready) return
            if (scoped) createScoped(true)
            else createApp()
          }}
        >
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="new-pipeline-target">
                {t(scoped ? 'page.owner' : 'page.scope.app')}
              </Label>
              <NativeSelect
                id="new-pipeline-target"
                className="w-full"
                value={chosen}
                onChange={(e) => setTarget(e.target.value)}
              >
                {options.map((o) => (
                  <option key={o.value} value={o.value}>
                    {o.label}
                  </option>
                ))}
              </NativeSelect>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="new-pipeline-name">{t('templates.name')}</Label>
              <Input
                id="new-pipeline-name"
                value={name}
                aria-invalid={nameProblem !== null}
                onChange={(e) => setName(e.target.value)}
              />
              <FieldProblem problem={nameProblem} />
            </div>
          </div>
          {apps.isError && !apps.data ? (
            <LoadError error={apps.error} onRetry={() => void apps.refetch()} />
          ) : null}
          {!apps.isLoading && !apps.isError && options.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              <Link
                to={scoped ? '/projects' : '/apps'}
                className="underline underline-offset-2"
              >
                {t(scoped ? 'page.needProject' : 'page.needApp')}
              </Link>
            </p>
          ) : null}
          {scoped ? (
            <details>
              <Summary className="text-sm font-medium text-muted-foreground">
                {t('page.editYaml')}
              </Summary>
              <Textarea
                aria-label={t('page.editYaml')}
                className="mt-2 h-56 font-mono text-xs"
                spellCheck={false}
                value={yaml}
                onChange={(e) => setYaml(e.target.value)}
              />
            </details>
          ) : null}
          {error ? (
            <Alert variant="destructive">
              <AlertDescription>{error.message}</AlertDescription>
            </Alert>
          ) : null}
          <ModalFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('templates.cancel')}
            </Button>
            {scoped ? (
              <Button
                type="button"
                variant="outline"
                disabled={!ready}
                onClick={() => createScoped(false)}
              >
                {t('page.createOnly')}
              </Button>
            ) : null}
            <Button type="submit" form={formId} disabled={!ready}>
              {busy
                ? t('templates.creating')
                : t(scoped ? 'page.createAndRun' : 'templates.use')}
            </Button>
          </ModalFooter>
        </form>
      </div>
    </ModalShell>
  )
}

// ref: 3182ba22e0ae
