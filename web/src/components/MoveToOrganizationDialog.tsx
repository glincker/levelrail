import { useState } from 'react'
import {
  ArrowLeftRightGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { LoadError } from '@/components/LoadError'
import {
  useOrganizationListOptional,
  useProjectMovePreview,
  useSetProjectOrganization,
} from '../queries/organizations'
import type { ProjectMovePlan } from '../queries/organizations'

const LISTS = [
  ['apps', 'apps'],
  ['databases', 'databases'],
  ['environments', 'environments'],
  ['pipelines', 'pipelines'],
  ['envVarKeys', 'env_var_keys'],
  ['domains', 'domains'],
] as const

export function PlanSummary({ plan }: { plan: ProjectMovePlan }) {
  const t = useUntypedNamespaceT('projectMove')
  return (
    <div className="max-h-60 space-y-2 overflow-y-auto text-sm">
      {LISTS.map(([label, field]) =>
        plan[field].length > 0 ? (
          <p key={field} className="break-words">
            <span className="font-medium">{t(label)}:</span>{' '}
            {plan[field].join(', ')}
          </p>
        ) : null,
      )}
      {(['blockers', 'warnings'] as const).map((kind) =>
        plan[kind].length > 0 ? (
          <div
            key={kind}
            role={kind === 'blockers' ? 'alert' : undefined}
            className={
              kind === 'blockers' ? 'text-destructive' : 'text-muted-foreground'
            }
          >
            <p className="font-medium">{t(kind)}</p>
            <ul className="list-disc pl-5">
              {plan[kind].map((issue) => (
                <li key={issue.code} className="break-words">
                  {t(issue.code)}: {issue.items.join(', ')}
                </li>
              ))}
            </ul>
          </div>
        ) : null,
      )}
    </div>
  )
}

// No-organization sentinel, mirrors MoveToProjectDialog's own
// NO_PROJECT_VALUE exactly and for the identical reason: base-ui's
// Select can't use an empty string as an item value, but
// PUT .../organization treats an empty org_id as "no organization".
const NO_ORGANIZATION_VALUE = '__none__'

export function MoveToOrganizationDialog({
  projectId,
  projectName,
  currentOrgId,
}: {
  projectId: string
  projectName: string
  currentOrgId?: string
}) {
  const t = useUntypedNamespaceT('projectMove')
  const [open, setOpen] = useState(false)
  const [confirmName, setConfirmName] = useState('')
  const [targetOrgId, setTargetOrgId] = useState(NO_ORGANIZATION_VALUE)
  const setProjectOrganization = useSetProjectOrganization()
  // Optional convenience only, see useOrganizationListOptional's own doc
  // comment: a failure to list organizations must degrade to "no
  // organizations available" rather than crash the project detail page
  // this trigger lives on.
  const organizationList = useOrganizationListOptional()
  const organizations = organizationList.data ?? []

  function handleOpenChange(next: boolean) {
    setOpen(next)
    setConfirmName('')
    if (next) {
      setTargetOrgId(currentOrgId || NO_ORGANIZATION_VALUE)
    } else {
      setProjectOrganization.reset()
    }
  }

  const resolvedTarget =
    targetOrgId === NO_ORGANIZATION_VALUE ? '' : targetOrgId
  const isNoop = (currentOrgId ?? '') === resolvedTarget
  const preview = useProjectMovePreview(
    projectId,
    resolvedTarget,
    open && !isNoop,
  )
  const ready =
    !isNoop &&
    preview.data !== undefined &&
    preview.data.blockers.length === 0 &&
    confirmName === projectName

  function handleMove() {
    setProjectOrganization.mutate(
      { projectId, orgId: resolvedTarget },
      {
        onSuccess: () => {
          setOpen(false)
          toast.add({
            title: t('moved', { name: projectName }),
            type: 'success',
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
        {t('trigger')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={t('title', { name: projectName })}
        subtitle={t('description')}
        focusBody
      >
        <div className="grid gap-4">
          {organizationList.isError && !organizationList.data ? (
            <LoadError
              error={organizationList.error}
              onRetry={() => void organizationList.refetch()}
            />
          ) : organizations.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('noTeams')}</p>
          ) : (
            <div className="space-y-1.5">
              <label
                htmlFor="move-target-organization"
                className="text-sm font-medium text-foreground"
              >
                {t('target')}
              </label>
              <Select
                value={targetOrgId}
                onValueChange={(value) => {
                  if (value) {
                    setTargetOrgId(value)
                    setConfirmName('')
                  }
                }}
              >
                <SelectTrigger id="move-target-organization" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NO_ORGANIZATION_VALUE}>
                    {t('noTeam')}
                    {currentOrgId ? '' : ` ${t('current')}`}
                  </SelectItem>
                  {organizations.map((o) => (
                    <SelectItem key={o.id} value={o.id}>
                      {o.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}

          {preview.isFetching ? (
            <p className="text-sm text-muted-foreground" role="status">
              {t('checking')}
            </p>
          ) : null}
          {preview.data ? <PlanSummary plan={preview.data} /> : null}
          {preview.isError ? (
            <p className="text-sm text-destructive" role="alert">
              {preview.error.message}
            </p>
          ) : null}
          {!isNoop && preview.data?.blockers.length === 0 ? (
            <div className="space-y-1.5">
              <label
                htmlFor="move-confirm-name"
                className="text-sm font-medium"
              >
                {t('confirmLabel', { name: projectName })}
              </label>
              <Input
                id="move-confirm-name"
                autoComplete="off"
                value={confirmName}
                onChange={(e) => {
                  setConfirmName(e.target.value)
                }}
              />
            </div>
          ) : null}

          {setProjectOrganization.isError ? (
            <p
              role="alert"
              className="flex items-start gap-1.5 text-sm text-destructive"
            >
              <TriangleAlertGlassIcon
                className="mt-0.5 size-6 shrink-0 text-tone-warning"
                aria-hidden="true"
              />
              {setProjectOrganization.error.message}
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
              {t('cancel')}
            </Button>
            <Button
              type="button"
              disabled={setProjectOrganization.isPending || !ready}
              onClick={handleMove}
            >
              {setProjectOrganization.isPending ? t('moving') : t('move')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
