import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CirclePlusGlassIcon,
  PencilGlassIcon,
  ShieldGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../../../lib/apiError'
import { hubStepUpMessage, useHubStepUp } from '../../../hooks/useHubStepUp'
import { hasCode } from '../../../queries/cloudflareApi'
import {
  isGrantsUnavailable,
  isNoEscalation,
  useCloudflareCan,
  useDeleteGrant,
  useGrants,
  type Grant,
} from '../../../queries/cloudflareGrants'
import { useCloudflareZones } from '../../../queries/cloudflareZones'
import {
  ActionChip,
  ExpiryChip,
  LockedChip,
  ScopeChip,
} from '../grants/GrantChips'
import { GrantSheet } from '../grants/GrantSheet'
import { groupByTeam } from '../grants/grantModel'
import type { CloudflareTabProps } from '../tabRegistry'

type Modal =
  | { kind: 'none' }
  | { kind: 'edit'; grant?: Grant }
  | { kind: 'remove'; grant: Grant }

function RemoveSheet({
  grant,
  onClose,
}: Readonly<{ grant: Grant; onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const del = useDeleteGrant()
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(
      isNoEscalation(e)
        ? t('grants.err.noEscalation')
        : hasCode(e, 'missing_grant')
          ? t('grants.err.missingGrant')
          : hasCode(e, 'forbidden')
            ? t('grants.err.forbidden')
            : hubStepUpMessage(e, t),
    ),
  )
  const run = async () => {
    await del.mutateAsync(grant.id)
    toast.add({ type: 'success', title: t('grants.removed') })
    onClose()
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="sm:max-w-md">
        <SheetHeader>
          <SheetTitle>{t('grants.removeTitle')}</SheetTitle>
          <SheetDescription>
            {t('grants.removeBody', { team: grant.team_name })}
          </SheetDescription>
        </SheetHeader>
        {error ? (
          <p role="alert" className="mx-4 text-sm text-destructive">
            {error}
          </p>
        ) : null}
        <SheetFooter className="flex-row justify-end">
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('grants.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={del.isPending}
            onClick={() => {
              setError('')
              void stepUp.run(run)
            }}
          >
            {t('grants.removeConfirm')}
          </Button>
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

export default function GrantsTab({ canWrite }: Readonly<CloudflareTabProps>) {
  const { t } = useTranslation('cloudflareHub')
  const q = useGrants()
  const zones = useCloudflareZones(true)
  const canShare = useCloudflareCan('cloudflare.share')
  const [modal, setModal] = useState<Modal>({ kind: 'none' })
  const [now] = useState(() => Date.now())
  const zoneList = useMemo(() => zones.data?.zones ?? [], [zones.data])
  const teams = useMemo(() => groupByTeam(q.data?.grants ?? []), [q.data])
  const mayEdit = canWrite || canShare
  const tierOf = (name: string) =>
    q.data?.actions.find((a) => a.name === name)?.tier ?? 'read'

  if (q.isPending) return <TableSkeleton columnCount={3} />
  if (q.isError) {
    if (isGrantsUnavailable(q.error)) return null
    const denied = q.error instanceof ApiError && q.error.status === 403
    return denied ? (
      <p role="status" className="text-sm text-muted-foreground">
        {t('grants.denied')}
      </p>
    ) : (
      <p role="alert" className="text-sm text-destructive">
        {t('grants.loadError')}
      </p>
    )
  }
  const { grants, actions, never_grantable } = q.data
  const openExisting = (teamId: string, scope: string) =>
    setModal({
      kind: 'edit',
      grant: grants.find((g) => g.team_id === teamId && g.scope === scope),
    })
  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted-foreground">{t('grants.intro')}</p>
        <Button
          type="button"
          size="sm"
          disabled={!mayEdit}
          onClick={() => setModal({ kind: 'edit' })}
        >
          <CirclePlusGlassIcon aria-hidden="true" />
          {t('grants.add')}
        </Button>
      </div>
      {teams.length === 0 ? (
        <EmptyState
          compact
          icon={<ShieldGlassIcon className="size-5" />}
          title={t('grants.emptyTitle')}
          description={t('grants.emptyBody')}
        />
      ) : (
        teams.map((team) => (
          <section
            key={team.teamId}
            aria-label={team.teamName}
            className="grid gap-2 rounded-lg bg-muted/50 p-3"
          >
            <h3 className="text-sm font-medium">{team.teamName}</h3>
            <ul className="grid gap-2">
              {team.grants.map((g) => (
                <li
                  key={g.id}
                  className="flex flex-wrap items-center gap-1.5 rounded-md bg-background p-2"
                >
                  <ScopeChip scope={g.scope} zones={zoneList} />
                  {g.actions.map((a) => (
                    <ActionChip key={a} name={a} tier={tierOf(a)} />
                  ))}
                  <ExpiryChip expiresAt={g.expires_at} now={now} />
                  <span className="ml-auto flex gap-1">
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      disabled={!mayEdit}
                      aria-label={t('grants.editAria', { team: g.team_name })}
                      onClick={() => setModal({ kind: 'edit', grant: g })}
                    >
                      <PencilGlassIcon aria-hidden="true" />
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      disabled={!mayEdit}
                      aria-label={t('grants.removeAria', { team: g.team_name })}
                      onClick={() => setModal({ kind: 'remove', grant: g })}
                    >
                      <TrashGlassIcon aria-hidden="true" />
                    </Button>
                  </span>
                </li>
              ))}
            </ul>
          </section>
        ))
      )}
      {never_grantable.length > 0 ? (
        <div
          role="group"
          aria-label={t('grants.rootOnly')}
          className="flex flex-wrap items-center gap-1.5"
        >
          <span className="text-xs text-muted-foreground">
            {t('grants.rootOnly')}
          </span>
          {never_grantable.map((n) => (
            <LockedChip key={n} name={n} />
          ))}
        </div>
      ) : null}
      {modal.kind === 'edit' ? (
        <GrantSheet
          key={modal.grant?.id ?? 'new'}
          grant={modal.grant}
          actions={actions}
          zones={zoneList}
          onOpenExisting={openExisting}
          onClose={() => setModal({ kind: 'none' })}
        />
      ) : null}
      {modal.kind === 'remove' ? (
        <RemoveSheet
          grant={modal.grant}
          onClose={() => setModal({ kind: 'none' })}
        />
      ) : null}
    </div>
  )
}

// ref: 30fdf8b2ab82
