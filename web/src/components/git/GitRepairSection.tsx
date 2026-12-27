import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { gitSettingsPath } from '../../lib/gitAccounts'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import {
  useGitSourceHealth,
  type GitHealthGroup,
} from '../../queries/gitSourceHealth'
import { useGitSource } from '../../queries/gitSources'

// Lazy: the dialog only loads once a repair is started.
const RepairSourcesDialog = lazy(() =>
  import('./RepairSourcesDialog').then((m) => ({
    default: m.RepairSourcesDialog,
  })),
)

function reconnectProvider(repo: string) {
  const host = repo.split('/')[0] ?? ''
  if (host === 'github.com') return 'github'
  if (host === 'bitbucket.org') return 'bitbucket'
  if (host.includes('gitlab')) return 'gitlab'
  return 'gitea'
}

const ReplaceSourceTokenDialog = lazy(() =>
  import('./ReplaceSourceTokenDialog').then((m) => ({
    default: m.ReplaceSourceTokenDialog,
  })),
)

// Only a source holding its own token can have it replaced here; a connected
// account is fixed by reconnecting.
function ReplaceTokenButton({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('gitRepos')
  const source = useGitSource(app).data
  const [open, setOpen] = useState(false)
  if (!source || source.connection_id || source.connection) return null
  return (
    <>
      <Button type="button" size="sm" onClick={() => setOpen(true)}>
        {t('token.action')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <ReplaceSourceTokenDialog app={app} onClose={() => setOpen(false)} />
        </Suspense>
      ) : null}
    </>
  )
}

// With app set it shows only that app's problem, for its git card.
export function GitRepairSection({ app }: Readonly<{ app?: string }>) {
  const { t } = useTranslation('gitRepos')
  const canWrite = useCanWriteSensitive()
  const { data } = useGitSourceHealth(app)
  const [repairing, setRepairing] = useState<GitHealthGroup | null>(null)

  // The git card already has its own webhook repair.
  const groups = (data?.groups ?? []).filter(
    (g) =>
      !app ||
      (g.cause !== 'webhook_missing' && g.apps.some((a) => a.name === app)),
  )
  const stacks = app ? [] : (data?.stacks ?? [])
  if (groups.length === 0 && stacks.length === 0 && !repairing) return null

  return (
    <section className="space-y-2" data-testid="git-repair">
      {app ? null : (
        <h2 className="text-sm font-semibold">{t('repair.heading')}</h2>
      )}
      {groups.map((g) => (
        <Alert key={`${g.repo_url}|${g.cause}|${g.branch ?? ''}`}>
          <TriangleAlertGlassIcon
            className="size-6 text-tone-warning"
            aria-hidden="true"
          />
          <AlertDescription className="space-y-2">
            <p>
              {t(`repair.cause.${g.cause}`, {
                count: g.apps.length + g.hidden_apps,
                repo: g.repo,
                branch: g.branch ?? '',
              })}
            </p>
            <TruncatedText
              className="block text-xs text-muted-foreground"
              text={g.apps.map((a) => a.name).join(', ')}
            />
            {g.suggested_url && g.suggestion_source !== 'same_name' ? (
              <p className="text-xs">
                {t('repair.nowAt', { url: g.suggested_url })}
              </p>
            ) : null}
            <div className="flex flex-wrap gap-2">
              {g.cause === 'webhook_missing'
                ? g.apps.map((a) => (
                    <Button
                      key={a.name}
                      size="sm"
                      variant="outline"
                      render={
                        <a href={`/apps/${encodeURIComponent(a.name)}`} />
                      }
                      nativeButton={false}
                    >
                      {t('repair.openApp', { app: a.name })}
                    </Button>
                  ))
                : null}
              {canWrite && app && g.cause === 'login_refused' ? (
                <ReplaceTokenButton app={app} />
              ) : null}
              {canWrite &&
              g.cause !== 'unreachable' &&
              g.cause !== 'webhook_missing' ? (
                <Button type="button" size="sm" onClick={() => setRepairing(g)}>
                  {t('repair.button')}
                </Button>
              ) : null}
              {g.cause === 'login_refused' || g.cause === 'repo_not_found' ? (
                <Button
                  size="sm"
                  variant="outline"
                  render={
                    <a href={gitSettingsPath(reconnectProvider(g.repo))} />
                  }
                  nativeButton={false}
                >
                  {t('repair.reconnect')}
                </Button>
              ) : null}
            </div>
          </AlertDescription>
        </Alert>
      ))}
      {stacks.map((s) => (
        <TruncatedText
          key={s.name}
          className="block text-xs text-muted-foreground"
          text={t('repair.stack', {
            name: s.name,
            url: s.repo_url,
            code: s.code,
          })}
        />
      ))}
      {repairing ? (
        <Suspense fallback={null}>
          <RepairSourcesDialog
            group={repairing}
            onClose={() => setRepairing(null)}
          />
        </Suspense>
      ) : null}
    </section>
  )
}

// ref: 6fefd5594288
