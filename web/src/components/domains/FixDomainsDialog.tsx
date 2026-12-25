import { useRef, useState } from 'react'
import { useQueries, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { WrenchGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useAbilities } from '../../hooks/useAbilities'
import { useHubStepUp } from '../../hooks/useHubStepUp'
import { domainScope } from '../../lib/standaloneDomain'
import { domainCheckQueryOptions } from '../../queries/domainCheck'
import {
  applyDnsRecord,
  domainDnsFixKeys,
  planDnsFix,
  type DnsFixPlan,
} from '../../queries/domainDnsFix'
import { domainKeys, type Domain } from '../../queries/domains'
import { isPlanChanged, usePublishTunnel } from '../../queries/tunnelPublish'

interface Target {
  app: string
  domain: string
}

type Result =
  | { state: 'running' | 'done' | 'changed' }
  | { state: 'failed'; message: string }

const writable = (p?: DnsFixPlan) =>
  p?.method === 'record' || p?.method === 'tunnel'

const replaces = (p: DnsFixPlan) => p.old.length > 0 || p.replaceConnector

// True when a fresh plan would write or overwrite something the user never saw.
function drifted(shown: DnsFixPlan, fresh: DnsFixPlan) {
  return (
    fresh.method !== shown.method ||
    fresh.next.join('\n') !== shown.next.join('\n') ||
    fresh.old.join('\n') !== shown.old.join('\n') ||
    (fresh.replaceConnector && !shown.replaceConnector)
  )
}

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

/** One button for every domain whose DNS is broken; hidden when none is. */
export function FixDomainsButton({ domains }: Readonly<{ domains: Domain[] }>) {
  const { t } = useTranslation('domains')
  const { can } = useAbilities()
  const allowed = can('root')
  const candidates = allowed ? domains.filter((d) => !d.automatic) : []
  // Same keys as the table's DNS cells, so no extra reads.
  const checks = useQueries({
    queries: candidates.map((d) => ({
      ...domainCheckQueryOptions(domainScope(d), d.domain),
      staleTime: 60_000,
    })),
  })
  const broken = candidates
    .filter((_, i) => {
      const status = checks[i]?.data?.status
      return status === 'not_resolving' || status === 'resolves_elsewhere'
    })
    .map((d) => ({ app: domainScope(d), domain: d.domain }))
  // Frozen at open, so rows do not vanish while their checks turn green.
  const [targets, setTargets] = useState<Target[] | null>(null)

  return (
    <>
      {broken.length > 0 ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => setTargets(broken)}
        >
          <WrenchGlassIcon size="1.4em" aria-hidden="true" />
          {t('fixAll.button', { count: broken.length })}
        </Button>
      ) : null}
      {targets ? (
        <FixDomainsDialog targets={targets} onClose={() => setTargets(null)} />
      ) : null}
    </>
  )
}

export function FixDomainsDialog({
  targets,
  onClose,
}: Readonly<{ targets: Target[]; onClose: () => void }>) {
  const { t } = useTranslation('domains')
  const qc = useQueryClient()
  const publish = usePublishTunnel()
  const stepError = useRef<unknown>(null)
  const stepUp = useHubStepUp('cloudflare', (e) => {
    stepError.current = e
  })
  const [ticks, setTicks] = useState<Record<string, boolean>>({})
  const [results, setResults] = useState<Record<string, Result>>({})
  const [shown, setShown] = useState<Record<string, DnsFixPlan>>({})
  const [phase, setPhase] = useState<'preview' | 'running' | 'finished'>(
    'preview',
  )
  const plans = useQueries({
    queries: targets.map((x) => ({
      queryKey: domainDnsFixKeys.plan(x.app, x.domain),
      queryFn: () => planDnsFix(x.app, x.domain),
      retry: false,
      refetchOnMount: 'always' as const,
      refetchOnWindowFocus: false,
      enabled: phase === 'preview',
    })),
  })
  const rows = targets.map((x, i) => {
    const q = plans[i]
    const plan = shown[x.domain] ?? q?.data
    const ticked =
      writable(plan) && (ticks[x.domain] ?? (plan && !replaces(plan)))
    return { ...x, plan, ticked: ticked === true, error: q?.error }
  })
  const loading = phase === 'preview' && plans.some((q) => q.isFetching)
  const chosen = rows.filter((r) => r.ticked)

  const writeTunnel = async (x: Target, shownPlan: DnsFixPlan) => {
    const out: { state?: 'done' | 'changed' } = {}
    stepError.current = null
    // Planned inside the callback: a step-up retry runs it again, maybe much later.
    await stepUp.settle(async () => {
      const plan = await planDnsFix(x.app, x.domain)
      if (drifted(shownPlan, plan)) {
        out.state = 'changed'
        return
      }
      await publish.mutateAsync({
        app_id: x.app,
        hostname: x.domain,
        dry_run: false,
        overwrite: plan.old.length > 0,
        replace_connector: plan.replaceConnector,
        plan_hash: plan.planHash,
      })
      out.state = 'done'
    })
    if (out.state) return out.state
    if (isPlanChanged(stepError.current)) return 'changed'
    throw stepError.current instanceof Error
      ? stepError.current
      : new Error(t('fixAll.cancelled'))
  }

  const fix = async (x: Target, plan: DnsFixPlan): Promise<Result> => {
    try {
      if (plan.method === 'record') {
        // The plan hash makes the server refuse if the records changed.
        await applyDnsRecord(x.app, x.domain, replaces(plan), plan.planHash)
      } else {
        return { state: await writeTunnel(x, plan) }
      }
      return { state: 'done' }
    } catch (e) {
      return { state: 'failed', message: message(e) }
    }
  }

  const run = async () => {
    const queue = chosen.flatMap((r) =>
      r.plan ? [{ app: r.app, domain: r.domain, plan: r.plan }] : [],
    )
    setShown(
      Object.fromEntries(
        rows.flatMap((r) => (r.plan ? [[r.domain, r.plan]] : [])),
      ),
    )
    setPhase('running')
    for (const x of queue) {
      setResults((s) => ({ ...s, [x.domain]: { state: 'running' } }))
      const result = await fix(x, x.plan)
      setResults((s) => ({ ...s, [x.domain]: result }))
    }
    setPhase('finished')
    await Promise.all(
      [domainKeys.all, ['apps'], ['dns-setup']].map((queryKey) =>
        qc.invalidateQueries({ queryKey }),
      ),
    )
  }

  const all = Object.values(results)
  const done = all.filter((r) => r.state === 'done').length
  const groups = [
    { id: 'create', rows: rows.filter((r) => r.plan && !replaces(r.plan)) },
    { id: 'replace', rows: rows.filter((r) => r.plan && replaces(r.plan)) },
    { id: 'pending', rows: rows.filter((r) => !r.plan) },
  ]

  return (
    <ModalShell
      open
      size="lg"
      keepOpenOnOutsidePress
      title={t('fixAll.title')}
      onOpenChange={(open) => {
        if (!open && phase !== 'running') onClose()
      }}
    >
      <div className="space-y-3">
        {groups.map((g) =>
          g.rows.length === 0 ? null : (
            <section key={g.id} className="space-y-1">
              {g.id === 'pending' ? null : (
                <h3 className="text-xs font-medium text-muted-foreground">
                  {t(`fixAll.group.${g.id}`)}
                </h3>
              )}
              <ul className="divide-y divide-foreground/10">
                {g.rows.map((r) => {
                  const result = results[r.domain]
                  const fixable = writable(r.plan)
                  return (
                    <li key={r.domain} className="flex items-start gap-2 py-2">
                      <Checkbox
                        aria-label={t('bulk.selectRow', { domain: r.domain })}
                        checked={r.ticked}
                        disabled={!fixable || phase !== 'preview'}
                        onCheckedChange={(on) => {
                          setTicks((s) => ({ ...s, [r.domain]: on }))
                        }}
                      />
                      <div className="min-w-0 flex-1 space-y-0.5 text-xs break-all">
                        <p className="text-sm font-medium">{r.domain}</p>
                        {r.plan?.old.map((o) => (
                          <p
                            key={o}
                            className="font-mono text-muted-foreground"
                          >
                            {t('fixAll.old')} <del>{o}</del>
                          </p>
                        ))}
                        {r.plan?.next.map((n) => (
                          <p key={n} className="font-mono">
                            {t('fixAll.new')} <ins>{n}</ins>
                          </p>
                        ))}
                        {r.plan?.replaceConnector ? (
                          <p className="text-tone-warning">
                            {t('fixAll.connector')}
                          </p>
                        ) : null}
                        {r.plan && !fixable ? (
                          <p className="text-muted-foreground">
                            {r.plan.method === 'exists'
                              ? t('fixAll.exists')
                              : (r.plan.message ?? t('fixAll.none'))}
                          </p>
                        ) : null}
                        {!r.plan ? (
                          <p className="text-muted-foreground">
                            {r.error ? message(r.error) : t('fixAll.planning')}
                          </p>
                        ) : null}
                      </div>
                      {result ? (
                        <p
                          role="status"
                          className={
                            result.state === 'done'
                              ? 'text-xs text-tone-success'
                              : result.state === 'running'
                                ? 'text-xs text-muted-foreground'
                                : 'max-w-1/3 text-xs text-tone-danger'
                          }
                        >
                          {result.state === 'failed'
                            ? result.message
                            : t(`fixAll.result.${result.state}`)}
                        </p>
                      ) : null}
                    </li>
                  )
                })}
              </ul>
            </section>
          ),
        )}
      </div>
      <ModalFooter
        status={
          phase === 'finished' ? (
            <span role="status">
              {t('fixAll.summary', { done, failed: all.length - done })}
            </span>
          ) : null
        }
      >
        <Button
          type="button"
          variant="outline"
          disabled={phase === 'running'}
          onClick={onClose}
        >
          {t(phase === 'finished' ? 'bulk.done' : 'bulk.cancel')}
        </Button>
        {phase === 'finished' ? null : (
          <Button
            type="button"
            disabled={phase !== 'preview' || loading || chosen.length === 0}
            onClick={() => void run()}
          >
            {t('fixAll.confirm', { count: chosen.length })}
          </Button>
        )}
      </ModalFooter>
      {stepUp.dialog}
    </ModalShell>
  )
}

// ref: 121792d91c8a
