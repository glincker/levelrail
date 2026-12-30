import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { ApiError } from '../../lib/apiError'
import { runFix, useRefreshCompliance } from '../../queries/deployCompliance'
import type { FixKind, FixResult } from '../../types/deployCompliance'

export interface FixTarget {
  app: string
  code: string
  kind: FixKind
}

interface Outcome {
  result?: FixResult
  error?: string
}

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

export function FixDialog({
  targets,
  onClose,
}: Readonly<{ targets: FixTarget[]; onClose: () => void }>) {
  const { t } = useTranslation('deployPolicies')
  const refresh = useRefreshCompliance()
  const [applied, setApplied] = useState<Record<string, Outcome>>({})
  const [running, setRunning] = useState(false)
  const [done, setDone] = useState(false)
  // Fresh previews for plans the server said had changed.
  const [reloaded, setReloaded] = useState<Record<string, Outcome>>({})
  const [changed, setChanged] = useState(false)

  // One app at a time, so the server is never asked to change several at once.
  const preview = useQuery({
    queryKey: ['deploy-policy-fix-preview', targets],
    queryFn: async () => {
      const out: Record<string, Outcome> = {}
      for (const x of targets) {
        try {
          out[x.app] = { result: await runFix(x.app, x.code, true) }
        } catch (e) {
          out[x.app] = { error: message(e) }
        }
      }
      return out
    },
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
  })
  const previewOf = (app: string) => reloaded[app] ?? preview.data?.[app]
  const ready = targets.filter(
    (x) => previewOf(x.app)?.result && !applied[x.app],
  )

  const failed = Object.values(applied).filter((o) => o.error).length

  async function apply() {
    setRunning(true)
    setChanged(false)
    const stale: FixTarget[] = []
    for (const x of ready) {
      let outcome: Outcome
      try {
        const hash = previewOf(x.app)?.result?.plan_hash
        outcome = { result: await runFix(x.app, x.code, false, hash) }
      } catch (e) {
        if (e instanceof ApiError && e.code === 'fix_changed') {
          stale.push(x)
          continue
        }
        outcome = { error: message(e) }
      }
      setApplied((prev) => ({ ...prev, [x.app]: outcome }))
    }
    for (const x of stale) {
      let next: Outcome
      try {
        next = { result: await runFix(x.app, x.code, true) }
      } catch (e) {
        next = { error: message(e) }
      }
      setReloaded((prev) => ({ ...prev, [x.app]: next }))
    }
    setChanged(stale.length > 0)
    setRunning(false)
    setDone(stale.length === 0)
    await refresh()
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !running) onClose()
      }}
      size="md"
      title={t('fix.title', { count: targets.length })}
      subtitle={t('fix.subtitle')}
    >
      <ul className="space-y-3">
        {targets.map((x) => {
          const before = previewOf(x.app)
          const after = applied[x.app]
          const plan = before?.result
          return (
            <li key={x.app} className="space-y-1 text-sm">
              <p className="font-medium wrap-anywhere">
                {x.app}: {t(`fix.kind.${x.kind}`)}
              </p>
              {!before ? (
                <p className="text-muted-foreground">{t('fix.checking')}</p>
              ) : before.error ? (
                <p className="wrap-anywhere text-destructive">{before.error}</p>
              ) : (
                <>
                  <ul className="font-mono text-xs">
                    {(plan?.changes ?? []).map((c) => (
                      <li key={c.field} className="wrap-anywhere">
                        {t('fix.change', {
                          field: c.field,
                          from: c.from || t('fix.unset'),
                          to: c.to,
                        })}
                      </li>
                    ))}
                  </ul>
                  {x.kind === 'read_only_root' ? (
                    <p className="text-muted-foreground">{t('fix.writable')}</p>
                  ) : null}
                  {plan?.restarts ? <p>{t('fix.restarts')}</p> : null}
                </>
              )}
              {after ? (
                <p
                  role="status"
                  className={
                    after.error ? 'wrap-anywhere text-destructive' : ''
                  }
                >
                  {after.error
                    ? t('fix.failed', { message: after.error })
                    : t(
                        after.result?.deploy_id
                          ? 'fix.appliedDeploy'
                          : 'fix.applied',
                      )}
                </p>
              ) : null}
            </li>
          )
        })}
      </ul>
      {changed ? (
        <p role="alert" className="text-sm text-destructive">
          {t('fix.changed')}
        </p>
      ) : null}
      <ModalFooter
        status={
          done && failed > 0 ? (
            <span role="status" className="text-destructive">
              {t('fix.someFailed', { count: failed })}
            </span>
          ) : null
        }
      >
        <Button
          type="button"
          variant="ghost"
          disabled={running}
          onClick={onClose}
        >
          {t(done ? 'fix.close' : 'fix.cancel')}
        </Button>
        {done ? null : (
          <Button
            type="button"
            disabled={running || ready.length === 0}
            onClick={() => void apply()}
          >
            {running
              ? t('fix.applying')
              : t('fix.apply', { count: ready.length })}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 5b5783c45aee
