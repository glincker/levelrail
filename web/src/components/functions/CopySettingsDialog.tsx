import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  COPY_FIELDS,
  type CopyChange,
  type CopyField,
} from '../../lib/functionSettingsCopy'
import { useApplyCopy, useCopyPlan } from '../../queries/functionSettingsCopy'
import { useFunctions } from '../../queries/functions'
import { useRunGuard } from './useRunGuard'

const MIB = 1024 * 1024

const toggle = <T,>(list: T[], item: T, on: boolean) =>
  on ? [...list, item] : list.filter((x) => x !== item)

export default function CopySettingsDialog({
  name,
  onClose,
}: Readonly<{ name: string; onClose: () => void }>) {
  const { t } = useTranslation('functions')
  const functions = useFunctions('24h')
  const plan = useCopyPlan(name)
  const apply = useApplyCopy()
  const [targets, setTargets] = useState<string[]>([])
  const [fields, setFields] = useState<CopyField[]>([...COPY_FIELDS])
  const busy = apply.isPending
  useRunGuard(busy)

  const others = (functions.data?.functions ?? []).filter(
    (f) => f.name !== name,
  )
  const results = apply.data
  const rows = plan.data
  const changing = rows?.filter((r) => r.changes.length > 0).length ?? 0

  const shown = (field: CopyField, v: number) => {
    if (v === 0) {
      return field === 'memory' ? t('copy.noLimit') : t('copy.serverDefault')
    }
    if (field === 'memory') {
      return t('copy.mib', { number: Math.round(v / MIB) })
    }
    return field === 'timeout' ? t('detail.seconds', { count: v }) : String(v)
  }
  const describe = (c: CopyChange) =>
    t('copy.change', {
      field: t(`copy.field.${c.field}`),
      from: shown(c.field, c.from),
      to: shown(c.field, c.to),
    })

  const pick = (
    id: string,
    label: string,
    checked: boolean,
    onChange: (on: boolean) => void,
  ) => (
    <div key={id} className="flex items-center gap-2">
      <Checkbox
        id={id}
        aria-label={label}
        checked={checked}
        disabled={busy}
        onCheckedChange={(v) => {
          plan.reset()
          onChange(v === true)
        }}
      />
      <Label htmlFor={id}>{label}</Label>
    </div>
  )

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !busy) onClose()
      }}
      keepOpenOnOutsidePress
      size="md"
      title={t('copy.title', { name })}
      subtitle={t('copy.help')}
    >
      <div className="space-y-4">
        {results ? null : (
          <>
            <fieldset className="space-y-2">
              <legend className="text-sm font-medium">
                {t('copy.settings')}
              </legend>
              {COPY_FIELDS.map((f) =>
                pick(
                  `copy-field-${f}`,
                  t(`copy.field.${f}`),
                  fields.includes(f),
                  (on) => setFields((cur) => toggle(cur, f, on)),
                ),
              )}
            </fieldset>
            <fieldset className="max-h-48 space-y-2 overflow-y-auto">
              <legend className="text-sm font-medium">
                {t('copy.targets')}
              </legend>
              {others.map((f) =>
                pick(
                  `copy-to-${f.name}`,
                  f.name,
                  targets.includes(f.name),
                  (on) => setTargets((cur) => toggle(cur, f.name, on)),
                ),
              )}
              {functions.isSuccess && others.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  {t('copy.none')}
                </p>
              ) : null}
            </fieldset>
          </>
        )}
        {plan.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {plan.error.message}
          </p>
        ) : null}
        {rows && !results ? (
          <ul className="space-y-1 text-sm">
            {rows.map((r) => (
              <li key={r.name} className="break-all">
                <span className="font-mono">{r.name}</span>:{' '}
                {r.blocked
                  ? t(`copy.blocked.${r.blocked}`)
                  : (r.error ??
                    (r.changes.length === 0
                      ? t('copy.same')
                      : r.changes.map(describe).join(', ')))}
              </li>
            ))}
          </ul>
        ) : null}
        {results ? (
          <ul className="space-y-1 text-sm" role="status">
            {results.map((r) => (
              <li key={r.name} className="break-all">
                <span className="font-mono">{r.name}</span>:{' '}
                {t(`copy.status.${r.status}`)}{' '}
                {r.blocked ? t(`copy.blocked.${r.blocked}`) : r.reason}{' '}
                {r.saved
                  ? t('copy.saved', {
                      fields: r.saved
                        .map((f) => t(`copy.field.${f}`))
                        .join(', '),
                    })
                  : null}
              </li>
            ))}
          </ul>
        ) : null}
      </div>
      <ModalFooter status={busy ? t('copy.running') : undefined}>
        <Button
          type="button"
          variant="outline"
          disabled={busy}
          onClick={onClose}
        >
          {results ? t('transfer.close') : t('kv.cancel')}
        </Button>
        {results ? null : rows ? (
          <Button
            type="button"
            disabled={busy || changing === 0}
            onClick={() => apply.mutate(rows)}
          >
            {t('copy.apply', { number: changing })}
          </Button>
        ) : (
          <Button
            type="button"
            disabled={
              plan.isPending || targets.length === 0 || fields.length === 0
            }
            onClick={() => plan.mutate({ targets, fields })}
          >
            {t('copy.plan')}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: f2eb3a633645
