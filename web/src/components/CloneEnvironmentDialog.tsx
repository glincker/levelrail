import { useState } from 'react'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { useNavigate } from '@tanstack/react-router'
import { CopyGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { toast } from '@/components/ui/toast'
import {
  useCloneEnvironment,
  useEnvironmentClonePreview,
} from '../queries/environmentClone'
import type { EnvironmentCloneAppInput } from '../types/environmentClone'
import { useEnvironmentListOptional } from '../queries/environments'
import { useAbilities } from '../hooks/useAbilities'
import { PresetCards } from './schedule/PresetCards'
import { RecommendFirstShell } from './schedule/RecommendFirstShell'
import { ApiError } from '../lib/apiError'
import {
  EMPTY_DOMAIN_REWRITE,
  domainRewritePayload,
  type CloneDomainRewrite,
} from '../lib/cloneDomainRewrite'
import { CloneDomainRewriteFields } from './CloneDomainRewriteFields'

// Per-app override state, keyed by source app name: an empty newName
// means "use the server's own auto-suggested name", an empty
// domainsText means "assign no domains", the same defaults GET
// .../clone/preview already documents.
interface AppOverride {
  newName: string
  domainsText: string
}

const COPY_CONFIG = 'config'
const COPY_SECRETS = 'secrets'

// First free "<name>-staging" (or "-copy" when the source already says staging), then a numbered one.
function suggestEnvironmentName(source: string, taken: string[]): string {
  const base = `${source}-${source.includes('staging') ? 'copy' : 'staging'}`
  let candidate = base
  for (let n = 2; taken.includes(candidate); n++) {
    candidate = `${base}-${n}`
  }
  return candidate
}

function parseDomains(text: string): string[] {
  return text
    .split(',')
    .map((d) => d.trim())
    .filter((d) => d !== '')
}

// CloneEnvironmentDialog is "apps environments clone"
// (cmd/levelrail-cli/apps_environments_clone.go) and POST/GET
// /api/v1/environments/{id}/clone[/preview]
// (internal/api/environment_clone.go) surfaced on the dashboard: type a
// name for the new environment, see exactly which apps would be cloned
// (with their own suggested new names, current domains that will NOT be
// carried over, and declared secret env vars), optionally override a
// name or assign domains per app, make an explicit secrets choice, then
// confirm. Domains and secret values are never copied silently, the
// same "be careful crossing a tier boundary" precedent promote.go's own
// preview note already sets for env vars.
export function CloneEnvironmentDialog({
  environmentId,
  environmentName,
  projectId,
}: {
  environmentId: string
  environmentName: string
  projectId: string
}) {
  const [open, setOpen] = useState(false)
  const tx = useUntypedNamespaceT('envDialogs')
  const [typedName, setTypedName] = useState<string | null>(null)
  const [copyMode, setCopyMode] = useState(COPY_CONFIG)
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [armTasks, setArmTasks] = useState(false)
  const [overrides, setOverrides] = useState<Record<string, AppOverride>>({})
  const [domainRewrite, setDomainRewrite] =
    useState<CloneDomainRewrite>(EMPTY_DOMAIN_REWRITE)
  const navigate = useNavigate()

  const existing = useEnvironmentListOptional(projectId).data ?? []
  const newName =
    typedName ??
    suggestEnvironmentName(
      environmentName,
      existing.map((e) => e.name),
    )
  // UX-only gate: the server refuses copy_secret_values without read:sensitive.
  const canCopySecrets = useAbilities().can('read:sensitive')
  const copySecretValues = canCopySecrets && copyMode === COPY_SECRETS
  const preview = useEnvironmentClonePreview(environmentId, newName)
  const clone = useCloneEnvironment(projectId)

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setTypedName(null)
      setCopyMode(COPY_CONFIG)
      setAdvancedOpen(false)
      setArmTasks(false)
      setOverrides({})
      setDomainRewrite(EMPTY_DOMAIN_REWRITE)
      clone.reset()
    }
  }

  function overrideFor(sourceApp: string): AppOverride {
    return overrides[sourceApp] ?? { newName: '', domainsText: '' }
  }

  function setOverride(sourceApp: string, patch: Partial<AppOverride>) {
    setOverrides((prev) => ({
      ...prev,
      [sourceApp]: { ...overrideFor(sourceApp), ...patch },
    }))
  }

  function handleClone() {
    const apps: EnvironmentCloneAppInput[] = Object.entries(overrides)
      .map(([sourceApp, o]) => ({
        source_app: sourceApp,
        new_name: o.newName.trim() || undefined,
        domains: parseDomains(o.domainsText),
      }))
      .filter((a) => a.new_name !== undefined || (a.domains?.length ?? 0) > 0)

    clone.mutate(
      {
        id: environmentId,
        input: {
          newEnvironmentName: newName.trim(),
          copySecretValues,
          apps,
          armScheduledTasks: armTasks,
          domainRewrite: domainRewritePayload(domainRewrite) ?? undefined,
        },
      },
      {
        onSuccess: (result) => {
          handleOpenChange(false)
          toast.add({
            title: tx('clone.toastTitle', { name: result.environment.name }),
            description: tx('clone.toastDescription', {
              count: result.apps.length,
            }),
            type: 'success',
          })
          void navigate({
            to: '/projects/$id/environments/$envId',
            params: { id: projectId, envId: result.environment.id },
          })
        },
      },
    )
  }

  const previewErrorMessage =
    preview.error instanceof ApiError ? preview.error.message : undefined
  const apps = preview.data?.apps ?? []
  const hasSecrets =
    apps.some((a) => a.secret_env_keys.length > 0) ||
    (preview.data?.environment_secret_env_keys.length ?? 0) > 0

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="md"
      trigger={
        <DialogTrigger render={<Button size="sm" variant="outline" />}>
          <CopyGlassIcon className="size-5" aria-hidden="true" />
          {tx('clone.trigger')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {tx('clone.title', { name: environmentName })}
          </DialogTitle>
          <DialogDescription>{tx('clone.description')}</DialogDescription>
        </ModalHeader>

        <RecommendFirstShell
          bare
          label={tx('clone.formLabel')}
          advancedOpen={advancedOpen}
          onAdvancedChange={setAdvancedOpen}
          advancedLabel={tx('clone.advanced')}
          onSubmit={() => undefined}
          recommended={
            <div className="space-y-3">
              <Field>
                <FieldLabel htmlFor="clone-new-environment-name">
                  {tx('clone.nameLabel')}
                </FieldLabel>
                <Input
                  id="clone-new-environment-name"
                  placeholder={tx('clone.namePlaceholder')}
                  value={newName}
                  onChange={(e) => {
                    setTypedName(e.target.value)
                  }}
                  autoFocus
                />
              </Field>

              <PresetCards
                ariaLabel={tx('clone.cardsLabel')}
                className="grid-cols-2 sm:grid-cols-2 lg:grid-cols-2"
                value={copyMode}
                onChange={setCopyMode}
                cards={[
                  {
                    id: COPY_CONFIG,
                    label: tx('clone.cardConfig'),
                    caption: tx('clone.cardConfigCaption'),
                  },
                  ...(canCopySecrets
                    ? [
                        {
                          id: COPY_SECRETS,
                          label: tx('clone.cardSecrets'),
                          caption: hasSecrets
                            ? tx('clone.cardSecretsCaption')
                            : tx('clone.cardSecretsNone'),
                        },
                      ]
                    : []),
                ]}
              />

              {copySecretValues ? (
                <p
                  role="note"
                  className="flex items-start gap-1.5 text-sm text-tone-warning"
                >
                  <TriangleAlertGlassIcon
                    className="mt-0.5 size-6 shrink-0"
                    aria-hidden="true"
                  />
                  {tx('clone.secretsConsequence')}
                </p>
              ) : null}

              {apps.some((a) => a.scheduled_task_count > 0) ? (
                <label className="flex items-start gap-2 text-sm">
                  <Checkbox
                    checked={armTasks}
                    onCheckedChange={(c) => {
                      setArmTasks(c === true)
                    }}
                  />
                  <span>
                    {tx('clone.armTasks')}
                    <span className="block text-xs text-muted-foreground">
                      {tx('clone.armTasksHint')}
                    </span>
                  </span>
                </label>
              ) : null}

              {newName.trim() && preview.isPending ? (
                <p className="text-sm text-muted-foreground">
                  {tx('clone.loading')}
                </p>
              ) : null}

              {newName.trim() && previewErrorMessage ? (
                <p className="flex items-start gap-1.5 text-sm text-destructive">
                  <TriangleAlertGlassIcon
                    className="mt-0.5 size-6 shrink-0 text-tone-warning"
                    aria-hidden="true"
                  />
                  {previewErrorMessage}
                </p>
              ) : null}

              {preview.data && apps.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  {tx('clone.noApps')}
                </p>
              ) : null}

              {preview.data && apps.length > 0 ? (
                <p role="status" className="text-sm text-muted-foreground">
                  {tx('clone.summary', { count: apps.length })}
                </p>
              ) : null}
            </div>
          }
          advanced={
            <div className="space-y-3">
              {preview.data && apps.length > 0 ? (
                <div className="max-h-64 space-y-3 overflow-y-auto rounded-md border border-border p-3">
                  {apps.map((a) => {
                    const o = overrideFor(a.source_app)
                    return (
                      <div
                        key={a.source_app}
                        className="space-y-2 border-b border-border pb-2 last:border-0 last:pb-0"
                      >
                        <div className="flex flex-wrap items-center gap-1.5 text-sm">
                          <span className="font-medium text-foreground">
                            {a.source_app}
                          </span>
                          <span
                            className="text-muted-foreground"
                            aria-hidden="true"
                          >
                            &rarr;
                          </span>
                          <span className="font-mono text-xs text-muted-foreground">
                            {o.newName.trim() || a.suggested_new_name}
                          </span>
                          {a.current_domains.length > 0 ? (
                            <Badge variant="outline" className="text-xs">
                              {tx('clone.domainsNotCopied', {
                                count: a.current_domains.length,
                              })}
                            </Badge>
                          ) : null}
                          {a.secret_env_keys.length > 0 ? (
                            <Badge variant="outline" className="text-xs">
                              {tx('clone.secretVars', {
                                count: a.secret_env_keys.length,
                              })}
                            </Badge>
                          ) : null}
                          {a.scheduled_task_count > 0 ? (
                            <Badge variant="outline" className="text-xs">
                              {tx('clone.scheduledTasks', {
                                count: a.scheduled_task_count,
                              })}
                            </Badge>
                          ) : null}
                        </div>
                        <div className="grid grid-cols-2 gap-2">
                          <Input
                            aria-label={tx('clone.appNewName', {
                              app: a.source_app,
                            })}
                            placeholder={a.suggested_new_name}
                            value={o.newName}
                            onChange={(e) => {
                              setOverride(a.source_app, {
                                newName: e.target.value,
                              })
                            }}
                          />
                          <Input
                            aria-label={tx('clone.appDomains', {
                              app: a.source_app,
                            })}
                            placeholder={tx('clone.domainsPlaceholder')}
                            value={o.domainsText}
                            onChange={(e) => {
                              setOverride(a.source_app, {
                                domainsText: e.target.value,
                              })
                            }}
                          />
                        </div>
                      </div>
                    )
                  })}
                </div>
              ) : null}

              {preview.data ? (
                <CloneDomainRewriteFields
                  value={domainRewrite}
                  onChange={setDomainRewrite}
                />
              ) : null}

              {preview.data ? <FieldHint>{preview.data.note}</FieldHint> : null}
            </div>
          }
        />

        {clone.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{clone.error.message}</AlertDescription>
          </Alert>
        ) : null}

        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              handleOpenChange(false)
            }}
          >
            {tx('clone.cancel')}
          </Button>
          <Button
            type="button"
            disabled={
              newName.trim() === '' ||
              !preview.data ||
              apps.length === 0 ||
              clone.isPending
            }
            onClick={handleClone}
          >
            {clone.isPending ? tx('clone.cloning') : tx('clone.submit')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
