import { lazy, Suspense, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { NativeSelect } from '@/components/ui/native-select'
import {
  hiddenDefault,
  missingEnvironments,
  planSetupCopy,
  type HookProblem,
  type SetupItem,
  type SetupResult,
  type SetupSnapshot,
} from '../../../lib/projectSetup'
import { projectListQueryOptions } from '../../../queries/projects'
import {
  useProjectHooks,
  useRepairWebhooks,
  useSetupSnapshot,
} from '../../../queries/projectSetup'
import { SetupRunGuard } from './SetupRunGuard'
import { clean, settingText, valueText, whyKey } from './setupText'

const CopySetupDialog = lazy(() =>
  import('./CopySetupDialog').then((m) => ({ default: m.CopySetupDialog })),
)

const CLI = 'levelrail-cli'

function findingKey(item: SetupItem): string {
  if (!item.kept) return 'finding.differs'
  return item.unsure ? 'finding.keptUnsure' : 'finding.kept'
}

interface Finding {
  key: string
  title: string
  why: string
  command?: string
}

export function ProjectSetupCard({ projectId }: { projectId: string }) {
  const t = useUntypedNamespaceT('projectSetup')
  const [like, setLike] = useState('')
  const [copying, setCopying] = useState(false)
  const [results, setResults] = useState<Record<string, SetupResult>>({})
  const projects = useQuery({ ...projectListQueryOptions(), retry: false })
  const mine = useSetupSnapshot(projectId)
  const other = useSetupSnapshot(like)
  const hooks = useProjectHooks(projectId)
  const repair = useRepairWebhooks(projectId)

  const problems = hooks.data?.problems ?? []
  const repairable = problems.filter((p) => p.repairable).map((p) => p.app)

  const hookFinding = (p: HookProblem): Finding => ({
    key: `${p.code}:${p.app}`,
    title: [
      t(`finding.${p.code}`, { app: clean(p.app) }),
      p.detail ? clean(p.detail) : '',
    ]
      .filter(Boolean)
      .join(' · '),
    why:
      p.polled && p.code !== 'git_connection_broken'
        ? t('why.polled')
        : t(`why.${p.code}`),
    command: p.repairable
      ? `${CLI} projects repair-webhooks ${projectId}`
      : p.code === 'webhook_delivery_failing'
        ? `${CLI} apps webhook-deliveries list ${clean(p.app)}`
        : p.code === 'webhook_unreachable'
          ? `${CLI} apps git-source webhook ${clean(p.app)}`
          : undefined,
  })

  const ownFindings = (s: SetupSnapshot): Finding[] => {
    const out: Finding[] = []
    if (
      s.quota &&
      Object.values(s.quota.effective_limits).every((n) => n === 0)
    ) {
      out.push({
        key: 'quota_unlimited',
        title: t('finding.quota_unlimited'),
        why: t('why.quota_unlimited'),
        command: `${CLI} quota set project ${s.id} --max-apps N --max-memory-mb N`,
      })
    }
    for (const e of s.envs) {
      if (e.kind === 'production' && !e.protected) {
        out.push({
          key: `unprotected:${e.id}`,
          title: t('finding.environment_unprotected', {
            environment: clean(e.name),
          }),
          why: t('why.protected'),
          command: `${CLI} apps environments update ${e.id} --protected=true`,
        })
      }
    }
    if (s.envs.length > 0 && s.defaultEnvId === '') {
      out.push({
        key: 'default_environment_unset',
        title: t('finding.default_environment_unset'),
        why: t('why.default_environment_unset'),
        command: `${CLI} apps environments set-default ${s.id} <environment>`,
      })
    }
    return out
  }

  const compareFindings = (
    from: SetupSnapshot,
    to: SetupSnapshot,
  ): Finding[] => [
    ...missingEnvironments(from, to).map((e) => ({
      key: `missing:${e.id}`,
      title: t('finding.environment_missing', { environment: clean(e.name) }),
      why: t('why.environment_missing'),
      command: `${CLI} apps environments create ${to.id} --name ${clean(e.name)}${e.protected ? ' --protected' : ''}`,
    })),
    ...planSetupCopy(from, to).map((item) => ({
      key: item.key,
      title: t(findingKey(item), {
        setting: settingText(t, item),
        here: valueText(t, item.now),
        there: valueText(t, item.source),
      }),
      why: t(whyKey(item)),
      command: item.kept
        ? undefined
        : `${CLI} projects copy-setup ${from.id} ${to.id}`,
    })),
  ]

  const loading =
    mine.isLoading || hooks.isLoading || (like !== '' && other.isLoading)
  const error = mine.error ?? other.error ?? hooks.error ?? repair.error
  const findings: Finding[] = [
    ...(mine.data ? ownFindings(mine.data) : []),
    ...(mine.data && other.data && like !== ''
      ? compareFindings(other.data, mine.data)
      : []),
    ...problems.map(hookFinding),
  ]
  const unread = hooks.data?.unread ?? []
  const incomplete =
    unread.length > 0 ||
    !!mine.data?.partial ||
    (like !== '' && !!other.data?.partial) ||
    (!!mine.data && hiddenDefault(mine.data))

  return (
    <Card>
      <CardHeader className="flex flex-wrap items-center justify-between gap-2">
        <CardTitle>{t('title')}</CardTitle>
        <label className="flex items-center gap-2 text-sm text-muted-foreground">
          {t('compareWith')}
          <NativeSelect
            value={like}
            onChange={(e) => {
              setLike(e.target.value)
            }}
          >
            <option value="">{t('compareNone')}</option>
            {(projects.data ?? [])
              .filter((p) => p.id !== projectId)
              .map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
          </NativeSelect>
        </label>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {error ? (
          <p role="alert" className="text-destructive">
            {clean(error.message)}
          </p>
        ) : null}
        {loading ? (
          <p className="text-muted-foreground">{t('loading')}</p>
        ) : null}
        {!loading && !error && !incomplete && findings.length === 0 ? (
          <p className="text-muted-foreground">{t('ok')}</p>
        ) : null}
        {findings.length > 0 ? (
          <ul className="max-h-80 divide-y divide-border overflow-y-auto">
            {findings.map((f) => (
              <li key={f.key} className="space-y-0.5 py-2">
                <p className="font-medium">{f.title}</p>
                <p className="text-muted-foreground">{f.why}</p>
                {f.command ? (
                  <code className="block text-xs break-all">{f.command}</code>
                ) : null}
              </li>
            ))}
          </ul>
        ) : null}
        {Object.entries(results).map(([app, result]) => (
          <p key={app} className="flex flex-wrap items-center gap-2">
            <span>{clean(app)}</span>
            <Badge
              variant={
                result.status === 'repaired' || result.status === 'already_ok'
                  ? 'success'
                  : 'destructive'
              }
            >
              {t(`status.${result.status}`)}
            </Badge>
            {result.detail ? (
              <span className="text-muted-foreground">
                {clean(result.detail)}
              </span>
            ) : null}
          </p>
        ))}
        {unread.length > 0 ? (
          <p className="text-muted-foreground">
            {t('unread', { apps: unread.map(clean).join(', ') })}
          </p>
        ) : null}
        {incomplete ? (
          <p className="text-muted-foreground">{t('partial')}</p>
        ) : null}
        <div className="flex flex-wrap gap-2">
          {repairable.length > 0 ? (
            <Button
              size="sm"
              disabled={repair.isPending}
              onClick={() => {
                setResults({})
                repair.mutate({
                  apps: repairable,
                  onResult: (app, result) => {
                    setResults((prev) => ({ ...prev, [app]: result }))
                  },
                })
              }}
            >
              {repair.isPending
                ? t('repairing')
                : t('repair', { total: repairable.length })}
            </Button>
          ) : null}
          {like !== '' ? (
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                setCopying(true)
              }}
            >
              {t('copy')}
            </Button>
          ) : null}
        </div>
      </CardContent>
      <SetupRunGuard running={repair.isPending} />
      {copying ? (
        <Suspense fallback={null}>
          <CopySetupDialog
            fromId={like}
            toId={projectId}
            onClose={() => {
              setCopying(false)
            }}
          />
        </Suspense>
      ) : null}
    </Card>
  )
}

// ref: 646ba83203a2
