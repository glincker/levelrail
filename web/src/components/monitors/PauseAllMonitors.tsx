import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PauseGlassIcon, PlayGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useUpdateMonitor } from '../../queries/monitors'
import type { Monitor } from '../../types/monitor'

// Which monitors "pause all" paused, so "resume all" leaves the others alone.
const PAUSED_KEY = 'draft:monitors.bulkPaused'

function readPaused(): string[] {
  try {
    const value: unknown = JSON.parse(
      window.localStorage.getItem(PAUSED_KEY) ?? '[]',
    )
    return Array.isArray(value)
      ? value.filter((v): v is string => typeof v === 'string')
      : []
  } catch {
    return []
  }
}

function writePaused(ids: string[]): void {
  try {
    if (ids.length) {
      window.localStorage.setItem(PAUSED_KEY, JSON.stringify(ids))
    } else {
      window.localStorage.removeItem(PAUSED_KEY)
    }
  } catch {
    // Storage unavailable: resume all then covers every paused monitor.
  }
}

interface Plan {
  enable: boolean
  targets: Monitor[]
  remembered: boolean
}

export function PauseAllMonitors({ monitors }: { monitors: Monitor[] }) {
  const { t } = useTranslation('monitors')
  const update = useUpdateMonitor()
  const [plan, setPlan] = useState<Plan | null>(null)
  const [running, setRunning] = useState(false)
  const [failures, setFailures] = useState<string[]>([])
  const active = monitors.filter((m) => m.enabled)
  const paused = monitors.filter((m) => !m.enabled)

  const askResume = () => {
    const ids = new Set(readPaused())
    const known = paused.filter((m) => ids.has(m.id))
    setPlan({
      enable: true,
      targets: known.length ? known : paused,
      remembered: known.length > 0,
    })
  }

  const run = async ({ enable, targets }: Plan) => {
    setRunning(true)
    setFailures([])
    const done: string[] = []
    const failed: string[] = []
    for (const m of targets) {
      try {
        await update.mutateAsync({ id: m.id, input: { enabled: enable } })
        done.push(m.id)
      } catch (err) {
        const message = err instanceof Error ? err.message : String(err)
        failed.push(t('bulk.failure', { name: m.name, message }))
      }
    }
    const stillPaused = new Set(paused.map((m) => m.id))
    const before = readPaused().filter((id) => stillPaused.has(id))
    writePaused(
      enable
        ? before.filter((id) => !done.includes(id))
        : [...new Set([...before, ...done])],
    )
    setFailures(failed)
    setRunning(false)
    setPlan(null)
    if (done.length) {
      toast.add({
        title: t(enable ? 'bulk.resumed' : 'bulk.paused', {
          count: done.length,
        }),
        type: 'success',
      })
    }
  }

  const description = !plan
    ? ''
    : plan.enable
      ? t(plan.remembered ? 'bulk.resumeRemembered' : 'bulk.resumeEvery', {
          count: plan.targets.length,
        })
      : t('bulk.pauseDescription', { count: plan.targets.length })

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={running || active.length === 0}
        onClick={() => {
          setPlan({ enable: false, targets: active, remembered: false })
        }}
      >
        <PauseGlassIcon className="size-5" aria-hidden="true" />
        {t('bulk.pauseAll')}
      </Button>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={running || paused.length === 0}
        onClick={askResume}
      >
        <PlayGlassIcon className="size-5" aria-hidden="true" />
        {t('bulk.resumeAll')}
      </Button>
      {failures.length ? (
        <div role="alert" className="basis-full text-xs text-destructive">
          <p>{t('bulk.failed', { count: failures.length })}</p>
          <ul>
            {failures.map((f) => (
              <li key={f}>{f}</li>
            ))}
          </ul>
        </div>
      ) : null}
      <ConfirmDialog
        open={plan !== null}
        onOpenChange={(open) => {
          if (!open && !running) setPlan(null)
        }}
        title={t(plan?.enable ? 'bulk.resumeAll' : 'bulk.pauseAll')}
        description={description}
        confirmLabel={t(plan?.enable ? 'bulk.resumeAll' : 'bulk.pauseAll')}
        pendingLabel={t('bulk.pending')}
        pending={running}
        error={null}
        onConfirm={() => {
          if (plan) void run(plan)
        }}
      />
    </>
  )
}
