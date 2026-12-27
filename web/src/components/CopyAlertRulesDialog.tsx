import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { DialogTrigger } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { RoleGate } from '@/components/ui/RoleGate'
import { useCopyAlertRules, type CopyAlertRulesResult } from '../queries/alerts'
import { useAppListOptional } from '../queries/apps'
import { LoadError } from './LoadError'

export function CopyAlertRulesDialog({ appName }: { appName: string }) {
  const { t } = useTranslation('alertSetup')
  const [open, setOpen] = useState(false)
  const [filter, setFilter] = useState('')
  const [selected, setSelected] = useState<string[]>([])
  const apps = useAppListOptional(open)
  const copy = useCopyAlertRules(appName)
  const names = (apps.data ?? [])
    .map((a) => a.name)
    .filter((n) => n !== appName)
  const shown = names.filter((n) => n.includes(filter.trim().toLowerCase()))
  const canApply =
    copy.data?.dry_run === true &&
    copy.data.results.some((r) => r.added.length > 0)

  function onOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setSelected([])
      setFilter('')
      copy.reset()
    }
  }

  // A changed selection makes the old preview wrong.
  function toggle(name: string, on: boolean) {
    setSelected((cur) => (on ? [...cur, name] : cur.filter((n) => n !== name)))
    copy.reset()
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      trigger={
        <DialogTrigger render={<Button type="button" variant="outline" />}>
          {t('copy.button')}
        </DialogTrigger>
      }
      title={t('copy.title')}
      subtitle={t('copy.description')}
    >
      <div className="space-y-3">
        <Input
          aria-label={t('copy.filter')}
          placeholder={t('copy.filter')}
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
        />
        {apps.isError ? (
          <LoadError error={apps.error} onRetry={() => void apps.refetch()} />
        ) : null}
        {apps.isSuccess && names.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('copy.noApps')}</p>
        ) : null}
        <ul className="max-h-64 space-y-1 overflow-y-auto">
          {shown.map((name) => (
            <li key={name} className="[content-visibility:auto]">
              <label className="flex items-center gap-2 py-1 text-sm">
                <Checkbox
                  checked={selected.includes(name)}
                  onCheckedChange={(on) => toggle(name, on)}
                />
                <span className="min-w-0 break-all">{name}</span>
              </label>
            </li>
          ))}
        </ul>
        {/* Always mounted, or screen readers miss the first preview. */}
        <ul className="space-y-2 text-sm" aria-live="polite">
          {copy.data?.results.map((r) => (
            <ResultRow key={r.app} result={r} dryRun={copy.data.dry_run} />
          ))}
        </ul>
        {copy.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {copy.error.message || t('copy.failed')}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          onClick={() => onOpenChange(false)}
        >
          {t('copy.close')}
        </Button>
        <RoleGate ability="write">
          <Button
            type="button"
            disabled={selected.length === 0 || copy.isPending}
            onClick={() =>
              copy.mutate({ targets: selected, dry_run: !canApply })
            }
          >
            {canApply ? t('copy.apply') : t('copy.preview')}
          </Button>
        </RoleGate>
      </ModalFooter>
    </ModalShell>
  )
}

function ResultRow({
  result,
  dryRun,
}: {
  result: CopyAlertRulesResult
  dryRun: boolean
}) {
  const { t } = useTranslation('alertSetup')
  const names = result.added.join(', ')
  return (
    <li className="rounded-md border border-border p-2 wrap-anywhere">
      <p className="font-medium">{result.app}</p>
      {result.status !== 'ok' ? (
        <p className="text-destructive">{result.message}</p>
      ) : result.added.length === 0 ? (
        <p className="text-muted-foreground">{t('copy.nothing')}</p>
      ) : (
        <p>
          {dryRun ? t('copy.willAdd', { names }) : t('copy.added', { names })}
        </p>
      )}
      {result.skipped.map((s) => (
        <p key={s.name} className="text-muted-foreground">
          {t('copy.skipped', { name: s.name, reason: s.reason })}
        </p>
      ))}
    </li>
  )
}

// ref: 3428e617283a
