import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { CopyButton } from '@/components/ui/copy-button'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { RelativeTime } from '@/components/kit/RelativeTime'
import {
  useErrorSuspects,
  type SuspectCommit,
  type SuspectDeploy,
} from '../../queries/errorSuspects'
import { SuspectRollback } from './SuspectRollback'

function deployLabel(d: SuspectDeploy): string {
  return d.commit_sha ? d.commit_sha.slice(0, 7) : d.deploy_id
}

/** Commit links come from the git provider, so only web addresses are followed. */
function CommitRef({ commit }: { commit: SuspectCommit }) {
  const sha = commit.sha.slice(0, 7)
  if (!commit.url || !/^https?:\/\//.test(commit.url)) {
    return <code className="text-xs">{sha}</code>
  }
  return (
    <a
      href={commit.url}
      target="_blank"
      rel="noopener noreferrer"
      className="font-mono text-xs underline underline-offset-2"
    >
      {sha}
    </a>
  )
}

/** SuspectCommits shows the deploy that likely introduced an error and its commits. */
export default function SuspectCommits({
  app,
  fingerprint,
}: {
  app: string
  fingerprint: string
}) {
  const { t } = useTranslation('errors')
  const { data, isPending, error } = useErrorSuspects(app, fingerprint)

  if (isPending) return <ListSkeleton rows={2} />
  if (error) {
    return (
      <Alert variant="destructive">
        <AlertDescription>
          {t('suspects.loadError', { message: error.message })}
        </AlertDescription>
      </Alert>
    )
  }
  const { deploy, previous } = data

  return (
    <section className="space-y-2" aria-label={t('suspects.title')}>
      <div className="flex flex-wrap items-center gap-2">
        <h4 className="text-xs font-medium text-muted-foreground">
          {t('suspects.title')}
        </h4>
        <div className="ml-auto flex flex-wrap gap-2">
          {deploy?.live && previous ? (
            <SuspectRollback
              app={app}
              previousId={previous.deploy_id}
              label={deployLabel(previous)}
            />
          ) : null}
          <CopyButton value={data.markdown}>{t('suspects.copy')}</CopyButton>
        </div>
      </div>
      {deploy ? (
        <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
          <Link
            to="/apps/$name/deploys/$deployId/logs"
            params={{ name: app, deployId: deploy.deploy_id }}
            className="font-medium underline underline-offset-2"
          >
            {t('suspects.deploy', { ref: deployLabel(deploy) })}
          </Link>
          <RelativeTime at={deploy.live_at} />
          {deploy.live ? (
            <Badge variant="success">{t('suspects.live')}</Badge>
          ) : null}
          <span className="text-xs text-muted-foreground">
            {data.matched_by === 'release'
              ? t('suspects.byRelease')
              : t('suspects.byTime')}
          </span>
        </p>
      ) : null}
      {data.commits.length > 0 ? (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {data.commits.map((c) => (
            <li key={c.sha} className="space-y-1 px-3 py-2 text-sm">
              <div className="flex flex-wrap items-center gap-2">
                <CommitRef commit={c} />
                <span className="min-w-0 break-words">{c.summary}</span>
                {c.likely ? (
                  <Badge variant="warning">{t('suspects.likely')}</Badge>
                ) : null}
                {c.author ? (
                  <span className="text-xs text-muted-foreground">
                    {c.author}
                  </span>
                ) : null}
              </div>
              {c.files && c.files.length > 0 ? (
                <p className="font-mono text-xs break-all text-muted-foreground">
                  {t('suspects.files', { files: c.files.join(', ') })}
                </p>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {data.notes.map((n) => (
        <p key={n.code} className="text-xs text-muted-foreground">
          {t(`suspects.notes.${n.code}`, { defaultValue: n.message })}
        </p>
      ))}
    </section>
  )
}
