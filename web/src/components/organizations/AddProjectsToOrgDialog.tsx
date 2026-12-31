import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQueries, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  organizationKeys,
  previewProjectMove,
  useSetProjectOrganization,
} from '../../queries/organizations'
import { projectListQueryOptions } from '../../queries/projects'
import { PlanSummary } from '../MoveToOrganizationDialog'

export function AddProjectsToOrgDialog({ orgId }: { orgId: string }) {
  const { t } = useTranslation('settings')
  const tm = useUntypedNamespaceT('projectMove')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        <PlusGlassIcon size="1.3em" aria-hidden="true" />
        {t('organizationDetail.fileProject')}
      </Button>
      {open ? (
        <ModalShell
          open
          onOpenChange={setOpen}
          size="md"
          title={t('organizationDetail.fileProject')}
          subtitle={tm('addSubtitle')}
          focusBody
        >
          <AddProjectsBody
            orgId={orgId}
            onClose={() => {
              setOpen(false)
            }}
          />
        </ModalShell>
      ) : null}
    </>
  )
}

function AddProjectsBody({
  orgId,
  onClose,
}: {
  orgId: string
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('projectMove')
  const projects = useQuery(projectListQueryOptions())
  const move = useSetProjectOrganization()
  const [picked, setPicked] = useState<string[]>([])
  const [accepted, setAccepted] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const candidates = (projects.data ?? []).filter((p) => p.org_id !== orgId)
  const chosen = candidates.filter((p) => picked.includes(p.id))
  const previews = useQueries({
    queries: chosen.map((p) => ({
      queryKey: [...organizationKeys.all, 'move-preview', p.id, orgId],
      queryFn: () => previewProjectMove(p.id, orgId),
      gcTime: 0,
      retry: false,
    })),
  })
  const ready =
    chosen.length > 0 &&
    accepted &&
    previews.every((q) => q.data !== undefined && q.data.blockers.length === 0)

  async function submit() {
    setBusy(true)
    setError(null)
    let moved = 0
    for (const p of chosen) {
      try {
        await move.mutateAsync({ projectId: p.id, orgId })
        moved++
      } catch (e) {
        setBusy(false)
        setError(`${p.name}: ${e instanceof Error ? e.message : String(e)}`)
        return
      }
    }
    toast.add({ title: t('addDone', { count: moved }), type: 'success' })
    onClose()
  }

  if (projects.isPending) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('addLoading')}
      </p>
    )
  }
  if (projects.isError) {
    return (
      <LoadError
        error={projects.error}
        onRetry={() => void projects.refetch()}
      />
    )
  }
  if (candidates.length === 0) {
    return (
      <div className="space-y-3">
        <p className="text-sm text-muted-foreground">{t('addNone')}</p>
        <Link to="/projects" className={buttonVariants({ size: 'sm' })}>
          {t('addGoProjects')}
        </Link>
      </div>
    )
  }
  return (
    <div className="space-y-4">
      <ul className="max-h-72 space-y-2 overflow-y-auto">
        {candidates.map((p) => {
          const preview = previews[chosen.findIndex((c) => c.id === p.id)]
          return (
            <li key={p.id} className="space-y-2">
              <label className="flex items-center gap-2 text-sm font-medium">
                <Checkbox
                  checked={picked.includes(p.id)}
                  disabled={busy}
                  onCheckedChange={(next) => {
                    setError(null)
                    setAccepted(false)
                    setPicked((cur) =>
                      next ? [...cur, p.id] : cur.filter((id) => id !== p.id),
                    )
                  }}
                />
                <span className="min-w-0 break-words">{p.name}</span>
              </label>
              {preview ? (
                <div className="pl-6">
                  {preview.isPending ? (
                    <p role="status" className="text-sm text-muted-foreground">
                      {t('checking')}
                    </p>
                  ) : null}
                  {preview.data ? <PlanSummary plan={preview.data} /> : null}
                  {preview.isError ? (
                    <LoadError
                      error={preview.error}
                      onRetry={() => void preview.refetch()}
                    />
                  ) : null}
                </div>
              ) : null}
            </li>
          )
        })}
      </ul>
      {chosen.length > 0 ? (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox
            checked={accepted}
            disabled={busy}
            onCheckedChange={(next) => {
              setAccepted(next)
            }}
          />
          <span>{t('addAccept')}</span>
        </label>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm break-words text-destructive">
          {error}
        </p>
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('cancel')}
        </Button>
        <Button
          type="button"
          disabled={!ready || busy}
          onClick={() => {
            void submit()
          }}
        >
          {busy ? t('moving') : t('addSubmit', { count: chosen.length })}
        </Button>
      </ModalFooter>
    </div>
  )
}

// ref: aafb358d51a6
