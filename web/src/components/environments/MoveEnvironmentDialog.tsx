import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArrowLeftRightGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import {
  useGlobalEnvironments,
  useMoveEnvironment,
  type MoveTarget,
} from '../../queries/globalEnvironments'
import { useProjectListOptional } from '../../queries/projects'
import { LoadError } from '../LoadError'
import { SharedEnvMoveImpact } from '../SharedEnvMoveImpact'
import { sharedEnvLayers } from '../sharedEnvImpactModel'

const NONE = '__none__'

// Moves an app or database between environments. A move that touches a
// protected environment needs an explicit acknowledgement and then waits
// for another person's approval.
export function MoveEnvironmentDialog({
  kind,
  name,
  currentEnvironmentId,
  projectId,
  ownKeys,
}: {
  kind: MoveTarget
  name: string
  currentEnvironmentId?: string
  /** Apps only: used to show which shared variables the move changes. */
  projectId?: string
  ownKeys?: string[]
}) {
  const { t } = useTranslation('environments')
  const [open, setOpen] = useState(false)
  const [target, setTarget] = useState(NONE)
  const [acknowledged, setAcknowledged] = useState(false)
  const environmentsQuery = useGlobalEnvironments()
  const environments = environmentsQuery.data ?? []
  const move = useMoveEnvironment(kind)
  const orgId = useProjectListOptional().data?.find(
    (p) => p.id === projectId,
  )?.org_id

  const resolved = target === NONE ? '' : target
  const current = currentEnvironmentId ?? ''
  const source = environments.find((e) => e.id === current)
  const dest = environments.find((e) => e.id === resolved)
  const gate = dest?.protected ? dest : source?.protected ? source : undefined
  const noop = resolved === current

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (next) {
      setTarget(current === '' ? NONE : current)
      setAcknowledged(false)
    } else {
      move.reset()
    }
  }

  function submit() {
    move.mutate(
      { name, environmentId: resolved, confirm: gate !== undefined },
      {
        onSuccess: (result) => {
          setOpen(false)
          toast.add({
            title: t(result.pending_approval ? 'move.pending' : 'move.moved', {
              name,
            }),
            type: 'success',
          })
        },
        onError: (error) => {
          toast.add({
            title: t('move.failed', { name }),
            description: error.message,
            type: 'error',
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
        {t('move.trigger')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={t('move.title', { name })}
        subtitle={t('move.description')}
        focusBody
      >
        <div className="grid gap-4">
          {environmentsQuery.isLoadingError ? (
            <LoadError
              error={environmentsQuery.error}
              onRetry={() => void environmentsQuery.refetch()}
            />
          ) : null}
          <div className="space-y-1.5">
            <label
              htmlFor="move-environment-target"
              className="text-sm font-medium text-foreground"
            >
              {t('move.field')}
            </label>
            <Select
              value={target}
              onValueChange={(next) => {
                if (next) {
                  setTarget(next)
                  setAcknowledged(false)
                }
              }}
            >
              <SelectTrigger id="move-environment-target" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE}>{t('move.none')}</SelectItem>
                {environments
                  .filter((e) => e.kind !== 'preview')
                  .map((e) => (
                    <SelectItem key={e.id} value={e.id}>
                      {e.name}
                      {e.id === current ? ` ${t('move.current')}` : ''}
                    </SelectItem>
                  ))}
              </SelectContent>
            </Select>
          </div>
          {kind === 'apps' && open && !noop ? (
            <SharedEnvMoveImpact
              before={sharedEnvLayers({
                orgId,
                projectId,
                environmentId: current,
              })}
              after={sharedEnvLayers({
                orgId,
                projectId,
                environmentId: resolved,
              })}
              ownKeys={ownKeys}
            />
          ) : null}
          {gate && !noop ? (
            <div className="space-y-3 rounded-lg border border-border bg-muted/40 p-3 text-sm">
              <p className="flex items-start gap-2 text-foreground">
                <TriangleAlertGlassIcon
                  className="mt-0.5 size-6 shrink-0 text-amber-600"
                  aria-hidden="true"
                />
                {t('move.protectedNotice', { environment: gate.name })}
              </p>
              <label className="flex items-center gap-2 text-muted-foreground">
                <Checkbox
                  checked={acknowledged}
                  onCheckedChange={setAcknowledged}
                  aria-label={t('move.confirmLabel')}
                />
                {t('move.confirmLabel')}
              </label>
            </div>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              {t('move.cancel')}
            </Button>
            <Button
              type="button"
              disabled={
                move.isPending || noop || (gate !== undefined && !acknowledged)
              }
              onClick={submit}
            >
              {move.isPending
                ? t('move.saving')
                : t(gate ? 'move.request' : 'move.save')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
