import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  InfoGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { SkeletonLine } from '@/components/kit'
import { LoadError } from '../LoadError'
import { formatDate } from '../../lib/formatDate'
import {
  useCompliance,
  useRemoveException,
} from '../../queries/deployCompliance'
import { projectListQueryOptions } from '../../queries/projects'
import type { PolicyRuleId } from '../../queries/deployPolicies'
import type { Finding, PolicyException } from '../../types/deployCompliance'
import { AllowDialog } from './AllowDialog'
import { FixDialog, type FixTarget } from './FixDialog'
import { PRESETS_ID } from './ruleChanges'

const ALL = 'all'
const AUTOMATIC = ['limits', 'read_only_root', 'pin_digest'] as const
const fixKey = (x: { app: string; code: string }) => `${x.app}/${x.code}`

function fixable(app: string, f: Finding): FixTarget | null {
  const fix = f.fix
  if (!fix?.automatic || fix.unavailable_reason || f.exception) return null
  if (f.mode === 'unknown') return null
  // A kind this build cannot describe gets no button.
  const kind = AUTOMATIC.find((k) => k === fix.kind)
  return kind ? { app, code: f.code, kind } : null
}

function Verdict({ finding }: Readonly<{ finding: Finding }>) {
  const { t } = useTranslation('deployPolicies')
  const state = finding.exception
    ? 'allowed'
    : finding.mode === 'enforce' || finding.mode === 'warn'
      ? finding.mode
      : 'unknown'
  const Icon =
    state === 'allowed'
      ? CheckGlassIcon
      : state === 'unknown'
        ? InfoGlassIcon
        : TriangleAlertGlassIcon
  return (
    <span className="inline-flex items-center gap-1 text-xs font-medium">
      <Icon
        aria-hidden="true"
        size="1.3em"
        className={
          state === 'enforce'
            ? 'text-destructive'
            : state === 'warn'
              ? 'text-tone-warning'
              : 'text-muted-foreground'
        }
      />
      {t(`compliance.state.${state}`)}
    </span>
  )
}

export function ComplianceList({ isRoot }: Readonly<{ isRoot: boolean }>) {
  const { t } = useTranslation('deployPolicies')
  const [project, setProject] = useState('')
  const projects = useQuery(projectListQueryOptions()).data
  const query = useCompliance(project)
  const remove = useRemoveException()
  const [ticked, setTicked] = useState<FixTarget[]>([])
  const [fixing, setFixing] = useState<FixTarget[] | null>(null)
  const [allowing, setAllowing] = useState<{
    app: string
    rule: PolicyRuleId
  } | null>(null)
  const [removing, setRemoving] = useState<PolicyException | null>(null)

  const data = query.data
  const apps = (data?.apps ?? []).filter((a) => (a.findings ?? []).length > 0)
  // A tick only stands while the finding it points at is still fixable.
  const open = new Set(
    apps.flatMap((a) =>
      (a.findings ?? []).flatMap((f) => {
        const x = fixable(a.app, f)
        return x ? [fixKey(x)] : []
      }),
    ),
  )
  const chosen = ticked.filter((x) => open.has(fixKey(x)))
  const kind = chosen[0]?.kind

  return (
    <section aria-label={t('compliance.title')} className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-medium">{t('compliance.title')}</h2>
        {Array.isArray(projects) && projects.length > 0 ? (
          <Select
            value={project || ALL}
            onValueChange={(v) => {
              setProject(v === ALL ? '' : (v ?? ''))
              setTicked([])
            }}
          >
            <SelectTrigger aria-label={t('compliance.project')}>
              <SelectValue>
                {projects.find((p) => p.id === project)?.name ??
                  t('compliance.allProjects')}
              </SelectValue>
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>{t('compliance.allProjects')}</SelectItem>
              {projects.map((p) => (
                <SelectItem key={p.id} value={p.id}>
                  {p.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : null}
      </div>
      {query.isError ? (
        <LoadError
          title={t('compliance.failed')}
          error={query.error}
          onRetry={() => void query.refetch()}
        />
      ) : !data ? (
        <SkeletonLine />
      ) : (
        <>
          {data.rules_on === 0 ? (
            <p className="text-sm">
              {t('compliance.noRules')}{' '}
              <Button
                type="button"
                variant="link"
                className="h-auto p-0"
                onClick={() => {
                  document.getElementById(PRESETS_ID)?.focus()
                }}
              >
                {t('compliance.usePreset')}
              </Button>
            </p>
          ) : (
            <p className="text-sm">
              {t('compliance.counts', {
                checked: data.checked,
                failing: data.failing,
                warning: data.warning,
                excepted: data.excepted,
              })}
            </p>
          )}
          {isRoot ? null : (
            <p className="text-xs text-muted-foreground">
              {t('compliance.rootOnly')}
            </p>
          )}
          {apps.length === 0 && (data.rules_on ?? 0) > 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('compliance.none', { count: data.rules_on })}
            </p>
          ) : null}
          {chosen.length > 0 ? (
            <Button
              type="button"
              size="sm"
              onClick={() => {
                setFixing(chosen)
              }}
            >
              {t('compliance.fixTicked', { count: chosen.length })}
            </Button>
          ) : null}
          {apps.map((a) => (
            <Card key={a.app}>
              <CardContent className="space-y-3">
                <h3 className="text-sm font-medium wrap-anywhere">{a.app}</h3>
                <ul className="space-y-3">
                  {(a.findings ?? []).map((f) => {
                    const target = fixable(a.app, f)
                    const rule = f.rule
                    const exception = f.exception
                    return (
                      <li key={`${f.rule}/${f.code}`} className="space-y-1">
                        <Verdict finding={f} />
                        <p className="text-sm wrap-anywhere">{f.message}</p>
                        {f.next_action ? (
                          <p className="text-xs wrap-anywhere text-muted-foreground">
                            {f.next_action}
                          </p>
                        ) : null}
                        {exception ? (
                          <p className="text-xs wrap-anywhere">
                            {t('compliance.allowed', {
                              who: exception.created_by,
                              until: formatDate(new Date(exception.expires_at)),
                              reason: exception.reason,
                            })}
                          </p>
                        ) : null}
                        {f.fix?.unavailable_reason && !exception ? (
                          <p className="text-xs text-muted-foreground">
                            {t('compliance.noFix', {
                              reason: f.fix.unavailable_reason,
                            })}
                          </p>
                        ) : null}
                        <div className="flex flex-wrap items-center gap-2">
                          {target ? (
                            <>
                              <Checkbox
                                aria-label={t('compliance.tick', {
                                  app: a.app,
                                  fix: t(`fix.kind.${target.kind}`),
                                })}
                                disabled={
                                  kind !== undefined && kind !== target.kind
                                }
                                checked={chosen.some(
                                  (x) => fixKey(x) === fixKey(target),
                                )}
                                onCheckedChange={(on) => {
                                  setTicked(
                                    on
                                      ? [...chosen, target]
                                      : chosen.filter(
                                          (x) => fixKey(x) !== fixKey(target),
                                        ),
                                  )
                                }}
                              />
                              <Button
                                type="button"
                                size="xs"
                                variant="outline"
                                aria-label={t('compliance.fixNamed', {
                                  app: a.app,
                                  fix: t(`fix.kind.${target.kind}`),
                                })}
                                onClick={() => {
                                  setFixing([target])
                                }}
                              >
                                {t('compliance.fix')}
                              </Button>
                              {f.fix?.restarts ? (
                                <span className="text-xs text-muted-foreground">
                                  {t('fix.restarts')}
                                </span>
                              ) : null}
                            </>
                          ) : f.fix?.kind === 'readiness' && !exception ? (
                            <Link
                              to="/apps/$name/health"
                              params={{ name: a.app }}
                              className="text-xs underline underline-offset-4"
                            >
                              {t('compliance.probe', { app: a.app })}
                            </Link>
                          ) : f.fix?.kind === 'egress_allowlist' &&
                            !exception ? (
                            <Link
                              to="/apps/$name/network"
                              params={{ name: a.app }}
                              className="text-xs underline underline-offset-4"
                            >
                              {t('compliance.egress', { app: a.app })}
                            </Link>
                          ) : null}
                          {isRoot && exception ? (
                            <Button
                              type="button"
                              size="xs"
                              variant="ghost"
                              onClick={() => {
                                setRemoving(exception)
                              }}
                            >
                              {t('compliance.remove')}
                            </Button>
                          ) : null}
                          {isRoot && !exception && f.mode !== 'unknown' ? (
                            <Button
                              type="button"
                              size="xs"
                              variant="ghost"
                              aria-label={t('compliance.allowNamed', {
                                app: a.app,
                                rule: t(`rules.${rule}.title`),
                              })}
                              onClick={() => {
                                setAllowing({ app: a.app, rule })
                              }}
                            >
                              {t('compliance.allow')}
                            </Button>
                          ) : null}
                        </div>
                      </li>
                    )
                  })}
                </ul>
              </CardContent>
            </Card>
          ))}
        </>
      )}
      {fixing ? (
        <FixDialog
          targets={fixing}
          onClose={() => {
            setFixing(null)
            setTicked([])
          }}
        />
      ) : null}
      {allowing ? (
        <AllowDialog
          app={allowing.app}
          rule={allowing.rule}
          maxDays={data?.exception_max_days}
          onClose={() => {
            setAllowing(null)
          }}
        />
      ) : null}
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(isOpen) => {
          if (!isOpen) setRemoving(null)
        }}
        title={t('compliance.removeTitle')}
        description={t('compliance.removeBody')}
        confirmLabel={t('compliance.remove')}
        tone="destructive"
        pending={remove.isPending}
        onConfirm={() => {
          if (removing)
            remove.mutate(removing.id, {
              onSuccess: () => {
                setRemoving(null)
              },
            })
        }}
      />
    </section>
  )
}

// ref: 43b701692103
