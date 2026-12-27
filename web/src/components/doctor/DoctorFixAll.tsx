import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { WrenchGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { FixCli } from '@/components/fixit/FixCli'
import { useBrand } from '../../hooks/useBrand'
import { useIsRoot } from '../../hooks/useIsRoot'
import { cliCommand } from '../../lib/cliCommand'
import { safeAutoFixes } from '../../lib/doctorModel'
import { formatBytes } from '../../lib/format'
import { useApplyFix, useFixes } from '../../queries/fixit'

/** DoctorFixAll applies every safe one-click fix after a confirmation that lists exactly what changes. */
export function DoctorFixAll({ onDone }: { onDone: () => void }) {
  const { t } = useTranslation(['settings', 'fixit'])
  const brand = useBrand()
  const isRoot = useIsRoot()
  const fixes = useFixes()
  const apply = useApplyFix()
  const [open, setOpen] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [pending, setPending] = useState(false)
  const [stale, setStale] = useState(false)
  const safe = safeAutoFixes(fixes.data ?? [])
  if (safe.length === 0) return null

  const consequences = safe.flatMap((f) => [
    f.title,
    ...f.changes.map(
      (c) =>
        `  ${c.label}${c.detail ? `: ${c.detail}` : ''}${c.bytes ? ` (${formatBytes(c.bytes)})` : ''}`,
    ),
  ])

  async function run() {
    setPending(true)
    setError(null)
    // One fix failing must not stop the rest, and a 200 can still mean not fixed.
    const failed: string[] = []
    for (const f of safe) {
      try {
        const res = await apply.mutateAsync({ id: f.id })
        if (res.outcome !== 'fixed' && res.outcome !== 'skipped') {
          const detail = t(`outcome.${res.outcome}`, {
            ns: 'fixit',
            detail: res.detail,
          })
          failed.push(`${f.title}: ${detail}`)
        }
      } catch (e) {
        failed.push(`${f.title}: ${e instanceof Error ? e.message : String(e)}`)
      }
    }
    setPending(false)
    if (failed.length === 0) {
      setOpen(false)
      onDone()
      return
    }
    // Rerunning now would unmount this dialog, so it waits for the close.
    setStale(true)
    setError(failed.join('; '))
  }

  function changeOpen(next: boolean) {
    setOpen(next)
    if (next) {
      setError(null)
    } else if (stale) {
      setStale(false)
      onDone()
    }
  }

  return (
    <div className="flex flex-wrap items-start gap-2">
      {isRoot ? (
        <Button
          type="button"
          size="sm"
          onClick={() => {
            changeOpen(true)
          }}
        >
          <WrenchGlassIcon size="1.4em" />
          {t('doctorPage.fixAll', { count: safe.length })}
        </Button>
      ) : null}
      <FixCli
        steps={[
          {
            label: t('doctorPage.fixAllCli'),
            command: cliCommand(brand, 'doctor --fix --apply'),
          },
        ]}
      />
      <ConfirmDialog
        open={open}
        onOpenChange={changeOpen}
        title={t('doctorPage.fixAllTitle', { count: safe.length })}
        description={t('doctorPage.fixAllBody')}
        consequences={consequences}
        confirmLabel={t('doctorPage.fixAllConfirm')}
        pendingLabel={t('doctorPage.fixAllPending')}
        pending={pending}
        error={error}
        onConfirm={() => void run()}
      />
    </div>
  )
}
