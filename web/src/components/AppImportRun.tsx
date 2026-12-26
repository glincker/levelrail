import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from '@tanstack/react-router'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  useRollbackAppImport,
  useStageAppImport,
  useVerifyAppImport,
  type AppImportItem,
  type AppImportSession,
} from '../queries/appImport'
import { useAbilities } from '../hooks/useAbilities'
import { useExperimentalFeatures } from '../hooks/useExperimental'
import { formatDate } from '../lib/formatDate'
import {
  dominantProjectId,
  groupOncePerRun,
  importGroupName,
  summarizeImport,
} from '../lib/appImportSummary'
import { useAppListOptional } from '../queries/apps'
import {
  fetchProjectGroups,
  useCreateProjectGroup,
  useSetProjectGroupMembers,
} from '../queries/projectGroups'
import { MigrationLiveProgress } from './MigrationLiveProgress'
import { isStaged, stateVariant } from './appImportFormat'

function ItemRow({
  item,
  canVerify,
  busy,
  interrupted,
  onVerify,
  onRetryStage,
}: {
  item: AppImportItem
  canVerify: boolean
  busy: boolean
  interrupted: boolean
  onVerify: () => void
  onRetryStage: () => void
}) {
  const { t } = useTranslation('migration')
  return (
    <li className="rounded-md border p-3 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{item.name}</span>
        {item.target && item.target !== item.name ? (
          <span className="text-xs text-muted-foreground">
            {t('appImport.run.importedAs', { name: item.target })}
          </span>
        ) : null}
        <Badge variant={stateVariant[item.state]}>
          {t(`appImport.state.${item.state}`)}
        </Badge>
        <div className="ml-auto flex items-center gap-2">
          {item.target && isStaged(item.state) ? (
            <>
              <Link
                to="/apps/$name"
                params={{ name: item.target }}
                className="text-xs underline underline-offset-2"
              >
                {t('appImport.run.openApp')}
              </Link>
              <Link
                to="/apps/$name/logs"
                params={{ name: item.target }}
                className="text-xs underline underline-offset-2"
              >
                {t('appImport.run.openLogs')}
              </Link>
            </>
          ) : null}
          {!canVerify && item.state === 'stage-failed' ? (
            <Button
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={onRetryStage}
            >
              {t('appImport.run.retry')}
            </Button>
          ) : null}
          {canVerify && isStaged(item.state) && item.state !== 'routed' ? (
            <Button
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={onVerify}
            >
              {item.state === 'verify-failed' || interrupted
                ? t('appImport.run.verifyAgain')
                : t('appImport.run.verifyOne')}
            </Button>
          ) : null}
        </div>
      </div>
      {interrupted ? (
        <p className="mt-1 text-xs text-muted-foreground">
          {t('appImport.run.interrupted')}
        </p>
      ) : null}
      {item.reason ? (
        <p className="mt-1 break-words text-xs text-muted-foreground">
          {item.reason}
        </p>
      ) : null}
    </li>
  )
}

// A staged app implies its planned databases exist: a failed one fails the stage.
function createdDatabases(items: AppImportItem[]): string[] {
  const names = items
    .filter((i) => i.selected && isStaged(i.state))
    .flatMap((i) => i.entry.databases ?? [])
    .flatMap((d) => (d.create && d.new_name ? [d.new_name] : []))
  return [...new Set(names)]
}

function LoadDataLinks({ databases }: { databases: string[] }) {
  const { t } = useTranslation('migration')
  // The dump import route needs root.
  const { can } = useAbilities()
  if (!can('root')) return null
  return (
    <ul className="flex w-full flex-wrap gap-x-4 gap-y-1">
      {databases.map((name) => (
        <li key={name}>
          <Link
            to="/databases/$name/overview"
            params={{ name }}
            hash="database-import"
            className="text-xs underline underline-offset-2"
          >
            {t('appImport.run.summary.loadData', { name })}
          </Link>
        </li>
      ))}
    </ul>
  )
}

function ImportSummary({ session }: { session: AppImportSession }) {
  const { t } = useTranslation('migration')
  const navigate = useNavigate()
  const canvasOn = useExperimentalFeatures().includes('canvas')
  const apps = useAppListOptional()
  const summary = summarizeImport(session.items)
  const databases = createdDatabases(session.items)
  const names = summary.created.map((i) => i.target ?? i.name)
  const projectOf = new Map(
    (Array.isArray(apps.data) ? apps.data : []).map(
      (a) => [a.name, a.project_id] as const,
    ),
  )
  const projectId = dominantProjectId(names, projectOf)
  const createGroup = useCreateProjectGroup(projectId)
  const setMembers = useSetProjectGroupMembers(projectId)
  const [opening, setOpening] = useState(false)

  const open = async () => {
    if (projectId === '') {
      void navigate({ to: '/apps' })
      return
    }
    setOpening(true)
    try {
      let groupId = ''
      if (canvasOn) {
        const label =
          importGroupName(summary.created) ||
          t('appImport.run.summary.groupFallback', {
            date: formatDate(new Date()),
          })
        const members = names.map((name) => ({ kind: 'app' as const, name }))
        groupId = await groupOncePerRun(session.id, async () => {
          const existing = (await fetchProjectGroups(projectId)).find(
            (g) =>
              g.name === label &&
              members.every((m) => g.members.some((x) => x.name === m.name)),
          )
          if (existing) return existing.id
          const g = await createGroup.mutateAsync(label)
          await setMembers.mutateAsync({ id: g.id, members })
          return g.id
        })
      }
      void navigate({
        to: '/projects/$id',
        params: { id: projectId },
        search: canvasOn
          ? {
              view: 'canvas',
              ...(groupId ? { node: `group:${groupId}` } : {}),
            }
          : {},
      })
    } catch (e) {
      toast.add({
        title: e instanceof Error ? e.message : String(e),
        type: 'error',
      })
    } finally {
      setOpening(false)
    }
  }

  return (
    <section
      aria-label={t('appImport.run.summary.title')}
      className="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-md border p-3 text-sm"
    >
      <p className="font-medium">
        {t('appImport.run.summary.created', { count: summary.created.length })}
      </p>
      {summary.failed.length > 0 ? (
        <p className="text-muted-foreground">
          {t('appImport.run.summary.failed', { count: summary.failed.length })}
        </p>
      ) : null}
      <p className="text-muted-foreground">
        {t('appImport.run.summary.carried', {
          volumes: summary.volumes,
          env: summary.envVars,
        })}
      </p>
      <Button
        className="ml-auto"
        disabled={opening}
        onClick={() => void open()}
      >
        {t('appImport.run.summary.openMap')}
      </Button>
      {databases.length > 0 ? <LoadDataLinks databases={databases} /> : null}
      {summary.failed.length > 0 ? (
        <ul className="w-full space-y-0.5 text-xs text-muted-foreground">
          {summary.failed.map((i) => (
            <li key={i.source_id} className="break-words">
              {i.name}
              {i.reason ? `: ${i.reason}` : ''}
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

export function AppImportRun({
  session,
  verifyView,
  onNext,
  onBack,
}: {
  session: AppImportSession
  verifyView: boolean
  onNext: () => void
  onBack: () => void
}) {
  const { t } = useTranslation('migration')
  const stage = useStageAppImport()
  const verify = useVerifyAppImport()
  const rollback = useRollbackAppImport()
  const [confirmRollback, setConfirmRollback] = useState(false)
  const items = session.items.filter((i) => i.selected)
  const stagedCount = items.filter((i) => isStaged(i.state)).length
  const verified = items.filter(
    (i) => i.state === 'verified' || i.state === 'routed',
  ).length
  const busy =
    session.running || stage.isPending || verify.isPending || rollback.isPending
  const error = stage.error ?? verify.error ?? rollback.error

  return (
    <div className="space-y-4">
      <div className="space-y-1">
        <h3 className="text-base font-semibold">
          {verifyView
            ? t('appImport.run.verifyTitle')
            : t('appImport.run.stageTitle')}
        </h3>
        <p className="text-sm text-muted-foreground">
          {verifyView
            ? t('appImport.run.verifyDescription')
            : t('appImport.run.stageDescription')}
        </p>
      </div>
      {!session.connected && !verifyView ? (
        <Alert>
          <AlertDescription>{t('appImport.run.needsToken')}</AlertDescription>
        </Alert>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        {verifyView ? (
          <Button
            disabled={busy || stagedCount === 0}
            onClick={() =>
              verify.mutate(
                { id: session.id },
                {
                  onError: (e) =>
                    toast.add({ title: e.message, type: 'error' }),
                },
              )
            }
          >
            {busy ? t('appImport.run.working') : t('appImport.run.verifyAll')}
          </Button>
        ) : items.length > 0 && stagedCount === items.length ? null : (
          <Button
            disabled={busy || !session.connected}
            onClick={() => stage.mutate({ id: session.id })}
          >
            {busy
              ? t('appImport.run.working')
              : stagedCount > 0
                ? t('appImport.run.resume')
                : t('appImport.run.stage')}
          </Button>
        )}
        {stagedCount > 0 ? (
          confirmRollback ? (
            <>
              <span className="text-xs">
                {t('appImport.run.rollbackConfirm')}
              </span>
              <Button
                size="sm"
                variant="destructive"
                disabled={busy}
                onClick={() => {
                  rollback.mutate({ id: session.id })
                  setConfirmRollback(false)
                }}
              >
                {t('appImport.run.rollbackYes')}
              </Button>
              <Button
                size="sm"
                variant="ghost"
                onClick={() => setConfirmRollback(false)}
              >
                {t('appImport.run.cancel')}
              </Button>
            </>
          ) : (
            <Button
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={() => setConfirmRollback(true)}
            >
              {t('appImport.run.rollback')}
            </Button>
          )
        ) : null}
      </div>
      {!verifyView &&
      !busy &&
      summarizeImport(session.items).created.length > 0 ? (
        <ImportSummary session={session} />
      ) : null}
      <MigrationLiveProgress
        session={session}
        verifyView={verifyView}
        active={busy}
      />
      <p className="text-xs text-muted-foreground">
        {verifyView
          ? t('appImport.run.verifyNote')
          : t('appImport.run.stageNote')}
      </p>
      {error ? (
        <Alert variant="destructive">
          <AlertDescription className="break-words whitespace-pre-wrap">
            {error.message}
          </AlertDescription>
        </Alert>
      ) : null}
      <ul className="space-y-2">
        {items.map((it) => (
          <ItemRow
            key={it.source_id}
            item={it}
            canVerify={verifyView}
            busy={busy}
            interrupted={it.state === 'building' && !session.running}
            onVerify={() =>
              verify.mutate({ id: session.id, items: [it.source_id] })
            }
            onRetryStage={() =>
              stage.mutate(
                { id: session.id, items: [it.source_id] },
                {
                  onError: (e) =>
                    toast.add({ title: e.message, type: 'error' }),
                },
              )
            }
          />
        ))}
      </ul>
      <div className="flex items-center gap-2">
        <Button variant="outline" onClick={onBack}>
          {t('appImport.back')}
        </Button>
        <Button
          disabled={verifyView ? verified === 0 : stagedCount === 0}
          onClick={onNext}
        >
          {verifyView
            ? t('appImport.run.toVolumes')
            : t('appImport.run.toVerify')}
        </Button>
      </div>
    </div>
  )
}
