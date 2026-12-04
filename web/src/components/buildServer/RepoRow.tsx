import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { STATUS_LABEL, STATUS_VARIANT } from '../../lib/pipelineStatus'
import {
  useConvertCIRepo,
  useLastPipelineRun,
  useRemoveCIRepo,
} from '../../queries/ciRepos'
import type { CIRepo } from '../../types/ciRepos'
import { PipelineStatusIcon } from '../PipelineStatusBadge'
import { PipelineRunTrustBadges } from '../PipelineTrustNotice'

const DEFAULT_PORT = '3000'

function LastRun({ app }: { app: string }) {
  const { t } = useTranslation('pipelines')
  const query = useLastPipelineRun(app)
  if (query.isLoading) return null
  if (query.error) {
    return (
      <span className="text-xs text-muted-foreground">
        {t('buildServer.runUnknown')}
      </span>
    )
  }
  const run = query.data
  if (!run) {
    return (
      <span className="text-xs text-muted-foreground">
        {t('buildServer.noRuns')}
      </span>
    )
  }
  return (
    <span className="flex flex-wrap items-center gap-2">
      <Link
        to="/apps/$name/pipelines/runs/$runId"
        params={{ name: app, runId: run.id }}
        className="flex items-center gap-2 rounded text-xs underline-offset-2 hover:underline"
      >
        <Badge variant={STATUS_VARIANT[run.status]}>
          <PipelineStatusIcon status={run.status} />
          {STATUS_LABEL[run.status]}
        </Badge>
        <span className="text-muted-foreground">
          {run.pipeline_name} #{run.number}
        </span>
      </Link>
      <PipelineRunTrustBadges run={run} />
    </span>
  )
}

export function RepoRow({ repo }: { repo: CIRepo }) {
  const { t } = useTranslation('pipelines')
  const remove = useRemoveCIRepo()
  const convert = useConvertCIRepo()
  const [dialog, setDialog] = useState<'remove' | 'convert' | null>(null)
  const [port, setPort] = useState(DEFAULT_PORT)
  const portNumber = Number(port)
  const portValid =
    Number.isInteger(portNumber) && portNumber >= 1 && portNumber <= 65535
  const portId = `ci-repo-port-${repo.name}`

  function close() {
    setDialog(null)
    remove.reset()
    convert.reset()
  }

  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3">
      <div className="min-w-0 flex-1 basis-56">
        <Link
          to="/apps/$name/pipelines"
          params={{ name: repo.name }}
          className="rounded text-sm font-medium text-foreground underline-offset-2 hover:underline"
        >
          {repo.name}
        </Link>
        <p className="truncate font-mono text-xs text-muted-foreground">
          {repo.repo_url
            ? [repo.repo_url, repo.branch].filter(Boolean).join(' @ ')
            : t('buildServer.noSource')}
        </p>
      </div>
      <LastRun app={repo.name} />
      <div className="flex gap-2">
        <Button
          size="sm"
          variant="outline"
          aria-label={t('buildServer.convertNamed', { name: repo.name })}
          onClick={() => setDialog('convert')}
        >
          {t('buildServer.convert')}
        </Button>
        <Button
          size="sm"
          variant="ghost"
          aria-label={t('buildServer.removeNamed', { name: repo.name })}
          onClick={() => setDialog('remove')}
        >
          {t('buildServer.remove')}
        </Button>
      </div>
      <ConfirmDialog
        open={dialog === 'remove'}
        onOpenChange={(open) => (open ? undefined : close())}
        title={t('buildServer.removeTitle', { name: repo.name })}
        consequences={[t('buildServer.removeBody')]}
        confirmLabel={t('buildServer.remove')}
        tone="destructive"
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => remove.mutate(repo.name, { onSuccess: close })}
      />
      <ConfirmDialog
        open={dialog === 'convert'}
        onOpenChange={(open) => (open ? undefined : close())}
        title={t('buildServer.convertTitle', { name: repo.name })}
        consequences={[t('buildServer.convertBody')]}
        confirmLabel={t('buildServer.convert')}
        pending={convert.isPending}
        confirmDisabled={!portValid}
        error={convert.error?.message}
        onConfirm={() =>
          convert.mutate(
            { name: repo.name, port: portNumber },
            {
              onSuccess: () => {
                toast.add({
                  title: t('buildServer.converted', { name: repo.name }),
                  type: 'success',
                })
                close()
              },
            },
          )
        }
      >
        <div className="flex items-center gap-3">
          <Label htmlFor={portId}>{t('buildServer.port')}</Label>
          <Input
            id={portId}
            type="number"
            min={1}
            max={65535}
            className="w-28"
            value={port}
            aria-invalid={!portValid}
            onChange={(e) => setPort(e.target.value)}
          />
        </div>
      </ConfirmDialog>
    </li>
  )
}

// ref: 678a55742fbe
