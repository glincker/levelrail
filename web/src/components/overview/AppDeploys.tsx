import { Suspense, lazy, useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { RelativeTime } from '@/components/kit'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import type { DeployAttempt } from '../../types/deployAttempt'
import {
  buildSeconds,
  SHORT_SHA,
  splitDuration,
} from '../pages/overviewHelpers'
import { rowView } from './deployState'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

const SHOWN = 5
const RollbackQuickDialog = lazy(() => import('./RollbackQuickDialog'))

function CopySha({ attempt }: Readonly<{ attempt: DeployAttempt }>) {
  const { t } = useTranslation('appOverview')
  const { copied, copy } = useCopyToClipboard()
  const full = attempt.commit_sha ?? attempt.id
  return (
    <span className="inline-flex items-center gap-0.5">
      <code className="font-mono text-xs">{full.slice(0, SHORT_SHA)}</code>
      <Button
        size="icon-sm"
        variant="ghost"
        aria-label={copied ? t('deploys.copied') : t('deploys.copySha')}
        onClick={() => copy(full)}
      >
        {copied ? (
          <CircleCheckGlassIcon className="size-3.5" aria-hidden="true" />
        ) : (
          <CopyGlassIcon className="size-3.5" aria-hidden="true" />
        )}
      </Button>
    </span>
  )
}

function StateCell({
  attempt,
  appDown,
}: Readonly<{ attempt: DeployAttempt; appDown: boolean }>) {
  const { t } = useTranslation('appOverview')
  const view = rowView(attempt, appDown)
  const secs = buildSeconds(attempt.started_at, attempt.finished_at)
  const dur = secs === null ? null : splitDuration(secs)
  return (
    <span className="inline-flex items-center gap-1.5 text-xs">
      <span
        aria-hidden="true"
        className={`size-2 shrink-0 rounded-full ${view.dot}`}
      />
      <span>{t(`state.${view.state}`)}</span>
      {dur ? (
        <span className="text-muted-foreground tabular-nums">
          {t('duration', dur)}
        </span>
      ) : null}
    </span>
  )
}

/** Latest deploys as a compact table; a row opens the deploy logs, the last cell rolls back or compares. */
export function AppDeploys({
  name,
  attempts,
  appDown = false,
  onDeploy,
}: Readonly<{
  name: string
  attempts: DeployAttempt[]
  appDown?: boolean
  onDeploy?: () => void
}>) {
  const { t } = useTranslation('appOverview')
  const navigate = useNavigate()
  const rows = attempts.slice(0, SHOWN)
  const [target, setTarget] = useState<DeployAttempt | null>(null)
  const open = (deployId: string) =>
    void navigate({
      to: '/apps/$name/deploys/$deployId/logs',
      params: { name, deployId },
    })
  return (
    <section
      aria-labelledby="app-deploys-title"
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex items-center justify-between gap-2">
        <h2 id="app-deploys-title" className="text-sm font-semibold">
          {t('deploys.title')}
        </h2>
        <Link
          to="/apps/$name/deploys"
          params={{ name }}
          className={buttonVariants({ variant: 'ghost', size: 'xs' })}
        >
          {t('deploys.viewAll')}
        </Link>
      </div>
      {rows.length === 0 ? (
        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <span>{t('deploys.none')}</span>
          {onDeploy ? (
            <Button size="xs" onClick={onDeploy}>
              {t('deploys.deployNow')}
            </Button>
          ) : null}
        </div>
      ) : (
        <Table density="compact">
          <TableHeader>
            <TableRow>
              <TableHead className="hidden @md:table-cell">
                {t('deploys.col.commit')}
              </TableHead>
              <TableHead>{t('deploys.col.message')}</TableHead>
              <TableHead>{t('deploys.col.state')}</TableHead>
              <TableHead className="hidden @md:table-cell">
                <span className="sr-only">{t('deploys.logs')}</span>
              </TableHead>
              <TableHead className="hidden @md:table-cell">
                {t('deploys.col.branch')}
              </TableHead>
              <TableHead className="hidden @4xl:table-cell">
                {t('deploys.col.author')}
              </TableHead>
              <TableHead>{t('deploys.col.when')}</TableHead>
              <TableHead>
                <span className="sr-only">{t('deploys.col.actions')}</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((a, i) => (
              <TableRow
                key={a.id}
                data-testid="deploy-row"
                className="cursor-pointer"
                onClick={(e) => {
                  // Buttons and links inside the row keep their own action.
                  if ((e.target as HTMLElement).closest('a,button')) return
                  open(a.id)
                }}
              >
                <TableCell className="hidden @md:table-cell">
                  <CopySha attempt={a} />
                </TableCell>
                <TableCell>
                  <span className="block max-w-20 truncate text-xs @md:max-w-56">
                    <ClipReveal text={a.commit_message?.split('\n')[0]} />
                    {rowView(a, appDown).showLive ? (
                      <Badge className="mr-1.5">{t('deploys.live')}</Badge>
                    ) : null}
                    {a.commit_message?.split('\n')[0] ?? (
                      <span className="text-muted-foreground">
                        {a.source ?? t('summary.redeploy')}
                      </span>
                    )}
                  </span>
                </TableCell>
                <TableCell>
                  <StateCell attempt={a} appDown={appDown} />
                </TableCell>
                <TableCell className="hidden @md:table-cell">
                  <Link
                    to="/apps/$name/deploys/$deployId/logs"
                    params={{ name, deployId: a.id }}
                    className={buttonVariants({ variant: 'ghost', size: 'xs' })}
                  >
                    {t('deploys.logs')}
                  </Link>
                </TableCell>
                <TableCell className="hidden @md:table-cell">
                  {a.branch ? (
                    <Badge variant="outline" className="max-w-32">
                      <TruncatedText
                        as="span"
                        text={a.branch}
                        className="truncate"
                      />
                    </Badge>
                  ) : null}
                </TableCell>
                <TableCell className="hidden text-xs text-muted-foreground @4xl:table-cell">
                  {a.author ?? a.source ?? ''}
                </TableCell>
                <TableCell className="text-xs text-muted-foreground tabular-nums">
                  <RelativeTime at={a.finished_at ?? a.started_at} live />
                </TableCell>
                <TableCell>
                  <Link
                    to="/apps/$name/deploys/$deployId/logs"
                    params={{ name, deployId: a.id }}
                    className={cn(
                      buttonVariants({ variant: 'ghost', size: 'xs' }),
                      '@md:hidden',
                    )}
                  >
                    {t('deploys.logs')}
                  </Link>
                  {a.status === 'succeeded' &&
                  i > 0 &&
                  !a.live &&
                  a.publish_state !== 'held' ? (
                    <>
                      <Button
                        variant="outline"
                        size="xs"
                        onClick={() => setTarget(a)}
                      >
                        {t('deploys.rollback')}
                      </Button>
                      <Link
                        to="/apps/$name/deploys/compare"
                        params={{ name }}
                        search={{ from: a.id }}
                        className={cn(
                          buttonVariants({ variant: 'ghost', size: 'xs' }),
                          'max-sm:hidden',
                        )}
                      >
                        {t('deploys.compare')}
                      </Link>
                    </>
                  ) : null}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      {target ? (
        <Suspense fallback={null}>
          <RollbackQuickDialog
            appName={name}
            attempt={target}
            onClose={() => setTarget(null)}
          />
        </Suspense>
      ) : null}
    </section>
  )
}
