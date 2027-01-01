import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalShell, ModalFooter } from '@/components/ui/modal-shell'
import { labelOf } from '@/lib/labelOf'
import { planMonitorImport, type ImportPlan } from '../../lib/monitorImport'
import { readTextFile } from '../../lib/readTextFile'
import { useCreateMonitor } from '../../queries/monitors'
import type { Monitor } from '../../types/monitor'

interface Outcome {
  created: number
  failed: { name: string; message: string }[]
}

export function ImportMonitors({ monitors }: { monitors: Monitor[] }) {
  const { t } = useTranslation('monitors')
  const create = useCreateMonitor()
  const [open, setOpen] = useState(false)
  const [plan, setPlan] = useState<ImportPlan | null>(null)
  const [unreadable, setUnreadable] = useState(false)
  const [busy, setBusy] = useState(false)
  const [outcome, setOutcome] = useState<Outcome | null>(null)
  const reasons: Record<string, string> = {
    type: t('import.reason.type'),
    inverted: t('import.reason.inverted'),
    target: t('import.reason.target'),
    method: t('import.reason.method'),
    credentials: t('import.reason.credentials'),
    duplicate: t('import.reason.duplicate'),
  }

  const close = () => {
    setOpen(false)
    setPlan(null)
    setUnreadable(false)
    setOutcome(null)
  }
  const read = async (file: File) => {
    const res = await readTextFile(file)
    const next = res.ok
      ? planMonitorImport(
          res.text,
          monitors.map((m) => m.name),
        )
      : null
    setPlan(next)
    setUnreadable(next === null)
    setOutcome(null)
  }
  // One at a time, so a server limit stops cleanly and every failure is named.
  const run = async () => {
    if (!plan) return
    setBusy(true)
    const done: Outcome = { created: 0, failed: [] }
    for (const m of plan.monitors) {
      try {
        await create.mutateAsync(m)
        done.created += 1
      } catch (e) {
        done.failed.push({
          name: m.name,
          message: e instanceof Error ? e.message : String(e),
        })
      }
    }
    setBusy(false)
    setPlan(null)
    setOutcome(done)
  }

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('import.button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={(next) => {
          if (!next && !busy) close()
        }}
        size="md"
        title={t('import.title')}
        subtitle={t('import.description')}
      >
        <div className="space-y-3 text-sm">
          <Input
            type="file"
            accept="application/json,.json"
            aria-label={t('import.file')}
            disabled={busy}
            onChange={(e) => {
              const file = e.target.files?.[0]
              if (file) void read(file)
            }}
          />
          {unreadable ? (
            <p className="text-destructive">{t('import.unreadable')}</p>
          ) : null}
          {plan ? (
            <>
              <p>{t('import.ready', { count: plan.monitors.length })}</p>
              <ul className="max-h-40 overflow-y-auto text-muted-foreground">
                {plan.monitors.map((m) => (
                  <li key={m.name} className="break-all">
                    {m.name}: {m.url ?? m.host}
                  </li>
                ))}
              </ul>
              {plan.stripped.length > 0 ? (
                <p className="text-tone-warning">
                  {t('import.stripped', { names: plan.stripped.join(', ') })}
                </p>
              ) : null}
              {plan.skipped.length > 0 ? (
                <>
                  <p>{t('import.skipped', { count: plan.skipped.length })}</p>
                  <ul className="max-h-32 overflow-y-auto text-muted-foreground">
                    {plan.skipped.map((s, i) => (
                      <li key={`${s.name}-${String(i)}`} className="break-all">
                        {s.name}: {labelOf(reasons, s.reason)}
                      </li>
                    ))}
                  </ul>
                </>
              ) : null}
            </>
          ) : null}
          {outcome ? (
            <div role="status">
              <p>{t('import.done', { count: outcome.created })}</p>
              <ul className="text-destructive">
                {outcome.failed.map((f) => (
                  <li key={f.name}>
                    {f.name}: {f.message}
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
        </div>
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={close}
          >
            {t('import.close')}
          </Button>
          <Button
            type="button"
            disabled={busy || !plan || plan.monitors.length === 0}
            onClick={() => void run()}
          >
            {busy ? t('import.creating') : t('import.create')}
          </Button>
        </ModalFooter>
      </ModalShell>
    </>
  )
}

// ref: 6544036aa8b8
