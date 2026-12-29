import { useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  GitBranchGlassIcon,
  ActivityGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { readDismissed, writeDismissed } from '@/lib/appRecommendations'
import { useGitSource } from '../../queries/gitSources'
import type { AppDetail } from '../../types/appDetail'
import type { DeployAttempt } from '../../types/deployAttempt'
import { AppHeaderBadges } from '../apps/AppHeaderBadges'
import { repoLabel } from '../pages/overviewHelpers'
import { LastChange } from './LastChange'
import type { AppFix } from './pickFix'
import { AutoUrlInfo } from './AutoUrlInfo'
import { TagChips } from './TagChips'
import { UrlLine } from './UrlLine'
import { useUrlReachability } from './useUrlReachability'
import { ClipReveal } from '@/components/ui/ClipReveal'

const chipClass =
  'inline-flex min-h-7 max-w-full min-w-0 items-center gap-1.5 rounded-md border border-border px-2 py-0.5 text-xs outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring/60 motion-reduce:transition-none'
const linkChipClass = `${chipClass} hover:bg-muted`

function Chip({ label, children }: { label: string; children: ReactNode }) {
  return (
    <span className={chipClass} title={label} role="group" aria-label={label}>
      {children}
    </span>
  )
}

/** Address, last change and quick links inside the hero; numbers live in HeroFacts. */
export function AppStatusStrip({
  app,
  attempts,
  url,
  attentionCount,
  fix = null,
}: Readonly<{
  app: AppDetail
  attempts: DeployAttempt[]
  url: string | null
  attentionCount: number
  fix?: AppFix | null
}>) {
  const { t } = useTranslation('appOverview')
  const git = useGitSource(app.name).data
  const { reach, shareUrl } = useUrlReachability(app, url)
  const [dismissed, setDismissed] = useState(() => readDismissed(app.name))
  const newest = attempts[0]
  const hasCheck = Boolean(app.health?.readiness ?? app.health?.liveness)
  const suggestCheck = !hasCheck && !dismissed.has('add_health_check')
  const domainCount = app.domains?.length ?? 0

  return (
    <section aria-label={t('summary.label')} className="space-y-2 text-sm">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <div className="flex min-w-0 items-center gap-0.5">
          <UrlLine
            appName={app.name}
            url={url}
            reach={reach}
            shareUrl={shareUrl}
          />
          <AutoUrlInfo appName={app.name} shown={url} />
        </div>
        <LastChange
          appName={app.name}
          nodeId={app.node_id}
          latest={newest}
          fix={fix}
        />
      </div>
      <ul
        aria-label={t('status.chips')}
        className="flex flex-wrap items-center gap-1.5"
      >
        <li>
          {hasCheck ? (
            <Link
              to="/apps/$name/health"
              params={{ name: app.name }}
              className={linkChipClass}
              title={t('status.health.title')}
            >
              <ActivityGlassIcon className="size-4" aria-hidden="true" />
              {t('status.health.on')}
            </Link>
          ) : (
            <Chip label={t('status.health.none')}>
              <ActivityGlassIcon
                className="size-4 text-muted-foreground"
                aria-hidden="true"
              />
              {t('status.health.none')}
              {suggestCheck ? (
                <>
                  <Link
                    to="/apps/$name/health"
                    params={{ name: app.name }}
                    className="font-medium text-primary hover:underline focus-visible:underline"
                  >
                    {t('status.health.add')}
                  </Link>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    aria-label={t('status.health.dismiss')}
                    onClick={() => {
                      const next = new Set(dismissed).add('add_health_check')
                      setDismissed(next)
                      writeDismissed(app.name, next)
                    }}
                  >
                    <XGlassIcon size="1.2em" aria-hidden="true" />
                  </Button>
                </>
              ) : null}
            </Chip>
          )}
        </li>
        {git ? (
          <li>
            <Badge variant="outline" className="max-w-48">
              <GitBranchGlassIcon aria-hidden="true" />
              <span className="truncate">
                <ClipReveal
                  text={`${repoLabel(git.repo_url)}${git.branch ? ` : ${git.branch}` : ''}`}
                />
                {repoLabel(git.repo_url)}
                {git.branch ? ` : ${git.branch}` : ''}
              </span>
            </Badge>
          </li>
        ) : null}
        <li className="contents">
          <TagChips appName={app.name} tags={app.tags} />
        </li>
        <li className="contents">
          <AppHeaderBadges
            app={app}
            attentionCount={attentionCount}
            isStatic={false}
          />
        </li>
        <li className="flex items-center gap-1">
          <Link
            to="/apps/$name/resources"
            params={{ name: app.name }}
            className={linkChipClass}
          >
            {t('status.resources')}
          </Link>
          <Link
            to="/apps/$name/domains"
            params={{ name: app.name }}
            className={linkChipClass}
          >
            {domainCount > 0 ? t('status.domains') : t('status.addDomain')}
          </Link>
        </li>
      </ul>
    </section>
  )
}
