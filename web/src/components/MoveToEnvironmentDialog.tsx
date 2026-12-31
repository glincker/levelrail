import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArrowLeftRightGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { LoadError } from '@/components/LoadError'
import { useSetAppEnvironment } from '../queries/apps'
import { useEnvironmentListOptional } from '../queries/environments'
import { useProjectListOptional } from '../queries/projects'
import { SharedEnvMoveImpact } from './SharedEnvMoveImpact'
import { sharedEnvLayers } from './sharedEnvImpactModel'

// base-ui can't use "" as an item value; "" means "no environment" on the wire.
const NO_ENVIRONMENT_VALUE = '__none__'

export function MoveToEnvironmentDialog({
  appName,
  projectId,
  currentEnvironmentId,
  ownKeys,
}: {
  appName: string
  projectId?: string
  currentEnvironmentId?: string
  /** The app's own variable names, which shared ones never override. */
  ownKeys?: string[]
}) {
  const { t } = useTranslation('projectMove')
  const [open, setOpen] = useState(false)
  const [targetEnvironmentId, setTargetEnvironmentId] =
    useState(NO_ENVIRONMENT_VALUE)
  const setAppEnvironment = useSetAppEnvironment()
  const environmentList = useEnvironmentListOptional(projectId ?? '')
  const environments = environmentList.data ?? []
  const orgId = useProjectListOptional().data?.find(
    (p) => p.id === projectId,
  )?.org_id

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (next) {
      setTargetEnvironmentId(currentEnvironmentId || NO_ENVIRONMENT_VALUE)
    } else {
      setAppEnvironment.reset()
    }
  }

  const resolvedTarget =
    targetEnvironmentId === NO_ENVIRONMENT_VALUE ? '' : targetEnvironmentId
  const isNoop = (currentEnvironmentId ?? '') === resolvedTarget
  // A protected target needs an explicit confirm, the same gate the CLI asks for.
  const targetProtected = environments.some(
    (e) => e.id === resolvedTarget && e.protected,
  )

  function handleMove() {
    setAppEnvironment.mutate(
      {
        name: appName,
        environmentId: resolvedTarget,
        confirm: targetProtected,
      },
      {
        onSuccess: (result) => {
          setOpen(false)
          const pending = 'pending_approval' in result
          toast.add({
            title: t(pending ? 'tagEnv.pending' : 'tagEnv.saved', {
              name: appName,
            }),
            type: pending ? 'info' : 'success',
          })
        },
      },
    )
  }

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <ArrowLeftRightGlassIcon className="size-5" aria-hidden="true" />
        {t('tagEnv.trigger')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={t('tagEnv.title', { name: appName })}
        subtitle={t('tagEnv.description')}
        focusBody
      >
        <div className="grid gap-4">
          {!projectId ? (
            <p className="text-sm text-muted-foreground">
              {t('tagEnv.needProject')}{' '}
              <a
                href="/projects"
                target="_blank"
                rel="noreferrer"
                className="underline"
              >
                {t('tagEnv.goProjects')}
              </a>
            </p>
          ) : environmentList.isError && !environmentList.data ? (
            <LoadError
              error={environmentList.error}
              onRetry={() => void environmentList.refetch()}
            />
          ) : environments.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('tagEnv.noEnvironments')}{' '}
              <a
                href={`/projects/${encodeURIComponent(projectId)}`}
                target="_blank"
                rel="noreferrer"
                className="underline"
              >
                {t('tagEnv.addEnvironment')}
              </a>
            </p>
          ) : (
            <div className="space-y-1.5">
              <label
                htmlFor="move-target-environment"
                className="text-sm font-medium text-foreground"
              >
                {t('tagEnv.field')}
              </label>
              <Select
                value={targetEnvironmentId}
                onValueChange={(value) => {
                  if (value) {
                    setTargetEnvironmentId(value)
                  }
                }}
              >
                <SelectTrigger id="move-target-environment" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NO_ENVIRONMENT_VALUE}>
                    {t('tagEnv.none')}
                    {currentEnvironmentId ? '' : ` ${t('tagEnv.current')}`}
                  </SelectItem>
                  {environments.map((e) => (
                    <SelectItem key={e.id} value={e.id}>
                      {e.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}

          {open && !isNoop ? (
            <SharedEnvMoveImpact
              before={sharedEnvLayers({
                orgId,
                projectId,
                environmentId: currentEnvironmentId,
              })}
              after={sharedEnvLayers({
                orgId,
                projectId,
                environmentId: resolvedTarget,
              })}
              ownKeys={ownKeys}
            />
          ) : null}

          {targetProtected ? (
            <p className="flex items-start gap-1.5 text-sm text-foreground">
              <TriangleAlertGlassIcon
                className="mt-0.5 size-6 shrink-0 text-tone-warning"
                aria-hidden="true"
              />
              {t('tagEnv.protected', { name: appName })}
            </p>
          ) : null}

          {setAppEnvironment.isError ? (
            <p
              role="alert"
              className="flex items-start gap-1.5 text-sm text-destructive"
            >
              <TriangleAlertGlassIcon
                className="mt-0.5 size-6 shrink-0 text-tone-warning"
                aria-hidden="true"
              />
              {setAppEnvironment.error.message}
            </p>
          ) : null}

          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              {t('tagEnv.cancel')}
            </Button>
            <Button
              type="button"
              disabled={
                setAppEnvironment.isPending ||
                !projectId ||
                environments.length === 0 ||
                isNoop
              }
              onClick={handleMove}
            >
              {setAppEnvironment.isPending
                ? t('tagEnv.saving')
                : t(targetProtected ? 'tagEnv.confirmSave' : 'tagEnv.save')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
