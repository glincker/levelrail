import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { useAppListOptional } from '../../queries/apps'
import {
  COPY_SECTIONS,
  OPT_IN_SECTIONS,
  useApplySettingsCopy,
  useSettingsCopyPlan,
  type CopyRow,
  type CopySection,
  type CopySettingsResponse,
  type CopyStatus,
} from '../../queries/appSettingsCopy'

const MAX_SPREAD_MINUTES = 24 * 60 - 1

const STATUS_STYLE: Record<CopyStatus, string> = {
  same: 'text-muted-foreground',
  would_copy: 'text-foreground',
  copied: 'text-tone-success',
  changed: 'text-tone-warning',
  source_empty: 'text-muted-foreground',
  invalid: 'text-tone-warning',
  protected: 'text-tone-warning',
  denied: 'text-destructive',
  not_found: 'text-destructive',
  failed: 'text-destructive',
}

// Rows that need no reading are summed up below the list instead.
const isQuiet = (row: CopyRow) =>
  row.status === 'same' || row.status === 'source_empty'

function CopyRows({ plan }: { plan: CopySettingsResponse }) {
  const { t } = useTranslation('appRows')
  const rows = plan.results.filter((r) => !isQuiet(r))
  const same = plan.counts.same ?? 0
  const skipped = plan.counts.source_empty
    ? plan.sections.filter((s) => !s.set)
    : []
  const shown = (value: string) => value || t('copySettings.inherited')
  return (
    <div className="grid gap-2">
      {rows.length > 0 ? (
        <ul
          aria-label={t('copySettings.listLabel')}
          className="max-h-64 divide-y divide-border overflow-auto rounded-md border border-border text-sm"
        >
          {rows.map((r) => (
            <li
              key={`${r.app}/${r.section ?? ''}`}
              className="flex flex-wrap items-baseline gap-x-2 px-3 py-1.5"
            >
              <span className="min-w-0 flex-1 font-medium break-words">
                {r.app}
              </span>
              {r.section ? (
                <span className="text-xs text-muted-foreground">
                  {t(`copySettings.section.${r.section}`)}
                </span>
              ) : null}
              <span className={STATUS_STYLE[r.status]}>
                {t(`copySettings.status.${r.status}`)}
              </span>
              {r.section && r.before !== r.after ? (
                <span className="w-full text-xs break-words text-muted-foreground">
                  {t('copySettings.change', {
                    before: shown(r.before),
                    after: shown(r.after),
                  })}
                </span>
              ) : null}
              {r.message ? (
                <span className="w-full text-xs break-words text-muted-foreground">
                  {r.message}
                </span>
              ) : null}
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-sm text-muted-foreground">
          {t('copySettings.nothing')}
        </p>
      )}
      {same > 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('copySettings.unchanged', { n: same })}
        </p>
      ) : null}
      {skipped.length > 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('copySettings.sourceEmpty', {
            app: plan.from,
            names: skipped
              .map((s) => t(`copySettings.section.${s.section}`))
              .join(', '),
          })}
        </p>
      ) : null}
    </div>
  )
}

/** CopySettingsDialog copies deploy settings of one app to the selected apps, showing every difference first. */
export function CopySettingsDialog({
  names,
  onClose,
}: {
  names: string[]
  onClose: (applied: boolean, notCopied?: string[]) => void
}) {
  const { t } = useTranslation('appRows')
  const sourceId = useId()
  const spreadId = useId()
  const apps = useAppListOptional()
  const [from, setFrom] = useState('')
  const [sections, setSections] = useState<CopySection[]>(
    COPY_SECTIONS.filter((s) => !OPT_IN_SECTIONS.includes(s)),
  )
  const [resetEmpty, setResetEmpty] = useState(false)
  const [spread, setSpread] = useState('')
  const minutes = /^\d+$/.test(spread) ? Number(spread) : 0
  const choice = {
    from,
    names,
    sections,
    resetEmpty,
    spreadMinutes: sections.includes('restart_schedule')
      ? Math.min(minutes, MAX_SPREAD_MINUTES)
      : 0,
  }
  const plan = useSettingsCopyPlan(choice)
  const apply = useApplySettingsCopy()
  const result = apply.data
  const busy = apply.isPending
  const expected = (plan.data?.results ?? []).filter(
    (r) => r.status === 'would_copy',
  )
  const error = apply.error ?? plan.error
  const together = plan.data?.warnings.find(
    (w) => w.code === 'restart_together',
  )
  const ports = plan.data?.warnings.find(
    (w) => w.code === 'health_port_differs',
  )
  const notCopied = [
    ...new Set(
      (result?.results ?? [])
        .filter((r) => r.status !== 'copied' && !isQuiet(r))
        .map((r) => r.app),
    ),
  ]
  // Another choice makes an earlier refusal meaningless.
  const change = (update: () => void) => {
    apply.reset()
    update()
  }
  const close = () => {
    onClose(result !== undefined, notCopied)
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !busy) close()
      }}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t(result ? 'copySettings.resultsTitle' : 'copySettings.title')}
          </DialogTitle>
          <DialogDescription>
            {result
              ? t('copySettings.summary', {
                  ok: result.counts.copied ?? 0,
                  apps: notCopied.length,
                })
              : t('copySettings.description')}
          </DialogDescription>
        </ModalHeader>
        {result ? (
          <CopyRows plan={result} />
        ) : (
          <>
            <div className="flex flex-col gap-1">
              <label htmlFor={sourceId} className="text-sm">
                {t('copySettings.source')}
              </label>
              <NativeSelect
                id={sourceId}
                value={from}
                disabled={busy}
                onChange={(e) => {
                  const next = e.target.value
                  change(() => setFrom(next))
                }}
              >
                <option value="">{t('copySettings.pickSource')}</option>
                {(apps.data ?? []).map((app) => (
                  <option key={app.name} value={app.name}>
                    {app.name}
                  </option>
                ))}
              </NativeSelect>
              {apps.error ? (
                <p role="alert" className="text-sm text-destructive">
                  {apps.error.message}
                </p>
              ) : null}
            </div>
            <fieldset className="grid gap-2 sm:grid-cols-2" disabled={busy}>
              <legend className="mb-1 text-sm">
                {t('copySettings.sections')}
              </legend>
              {COPY_SECTIONS.map((s) => (
                <label key={s} className="flex items-center gap-2 text-sm">
                  <Checkbox
                    checked={sections.includes(s)}
                    disabled={busy}
                    onCheckedChange={(on) => {
                      change(() =>
                        setSections(
                          COPY_SECTIONS.filter((x) =>
                            x === s ? on : sections.includes(x),
                          ),
                        ),
                      )
                    }}
                  />
                  {t(`copySettings.section.${s}`)}
                </label>
              ))}
            </fieldset>
            <label className="flex items-start gap-2 text-sm">
              <Checkbox
                checked={resetEmpty}
                disabled={busy}
                onCheckedChange={(on) => {
                  change(() => setResetEmpty(on))
                }}
              />
              {t('copySettings.reset')}
            </label>
            {sections.includes('restart_schedule') ? (
              <div className="flex flex-col gap-1">
                <label htmlFor={spreadId} className="text-sm">
                  {t('copySettings.spread')}
                </label>
                <Input
                  id={spreadId}
                  inputMode="numeric"
                  autoComplete="off"
                  value={spread}
                  disabled={busy}
                  className="h-8 w-24"
                  onChange={(e) => {
                    const next = e.target.value.trim()
                    change(() => setSpread(next))
                  }}
                />
              </div>
            ) : null}
            {together ? (
              <p className="flex items-start gap-1.5 text-sm text-foreground">
                <TriangleAlertGlassIcon
                  className="mt-0.5 size-5 shrink-0 text-tone-warning"
                  aria-hidden="true"
                />
                {t('copySettings.together', { n: together.count })}
              </p>
            ) : null}
            {ports ? (
              <p className="flex items-start gap-1.5 text-sm text-foreground">
                <TriangleAlertGlassIcon
                  className="mt-0.5 size-5 shrink-0 text-tone-warning"
                  aria-hidden="true"
                />
                {t('copySettings.portDiffers', { n: ports.count })}
              </p>
            ) : null}
            {plan.data ? <CopyRows plan={plan.data} /> : null}
            {plan.isFetching ? (
              <p role="status" className="text-sm text-muted-foreground">
                {t('bulkBar.checking')}
              </p>
            ) : null}
          </>
        )}
        {error && !result ? (
          <div className="flex flex-wrap items-center gap-2">
            <p role="alert" className="text-sm text-destructive">
              {error.message}
            </p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={busy || plan.isFetching}
              onClick={() => {
                change(() => void plan.refetch())
              }}
            >
              {t('copySettings.retry')}
            </Button>
          </div>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={close}
          >
            {result
              ? notCopied.length > 0
                ? t('bulkBar.keepFailed', { count: notCopied.length })
                : t('bulkBar.close')
              : t('bulkBar.cancel')}
          </Button>
          {result ? null : (
            <Button
              type="button"
              disabled={
                expected.length === 0 ||
                busy ||
                plan.isFetching ||
                error !== null
              }
              onClick={() => {
                apply.mutate({ choice, expected })
              }}
            >
              {busy
                ? t('bulkBar.working')
                : t('copySettings.apply', { n: expected.length })}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: ff48feb638ca
