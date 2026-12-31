import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { emptyCheck, type CheckDraft } from '../../lib/monitorChecks'

function CheckList({
  title,
  keyLabel,
  keyPlaceholder,
  keyMaxLength,
  addLabel,
  checks,
  onChange,
}: {
  title: string
  keyLabel: string
  keyPlaceholder: string
  keyMaxLength?: number
  addLabel: string
  checks: CheckDraft[]
  onChange: (next: CheckDraft[]) => void
}) {
  const { t } = useTranslation('monitors')
  const id = useId()
  const patch = (target: number, p: Partial<CheckDraft>) => {
    onChange(checks.map((c) => (c.id === target ? { ...c, ...p } : c)))
  }
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">{title}</legend>
      {checks.map((c, i) => (
        <div key={c.id} className="flex flex-wrap items-end gap-2">
          <div className="min-w-36 flex-1 space-y-1">
            <Label htmlFor={`${id}-key-${c.id}`}>{keyLabel}</Label>
            <Input
              id={`${id}-key-${c.id}`}
              required
              maxLength={keyMaxLength}
              placeholder={keyPlaceholder}
              value={c.key}
              onChange={(e) => {
                patch(c.id, { key: e.target.value })
              }}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor={`${id}-match-${c.id}`}>
              {t('form.checks.match')}
            </Label>
            <NativeSelect
              id={`${id}-match-${c.id}`}
              value={c.match}
              onChange={(e) => {
                patch(c.id, {
                  match: e.target.value === 'equals' ? 'equals' : 'present',
                })
              }}
            >
              <option value="present">{t('form.checks.present')}</option>
              <option value="equals">{t('form.checks.equals')}</option>
            </NativeSelect>
          </div>
          {c.match === 'equals' ? (
            <div className="min-w-36 flex-1 space-y-1">
              <Label htmlFor={`${id}-value-${c.id}`}>
                {t('form.checks.value')}
              </Label>
              <Input
                id={`${id}-value-${c.id}`}
                autoComplete="off"
                value={c.value}
                onChange={(e) => {
                  patch(c.id, { value: e.target.value })
                }}
              />
            </div>
          ) : null}
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label={t('form.checks.remove', { list: title, n: i + 1 })}
            onClick={() => {
              onChange(checks.filter((x) => x.id !== c.id))
            }}
          >
            <TrashGlassIcon className="size-5" aria-hidden="true" />
          </Button>
        </div>
      ))}
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          onChange([
            ...checks,
            emptyCheck(Math.max(0, ...checks.map((c) => c.id)) + 1),
          ])
        }}
      >
        <PlusGlassIcon className="size-5" aria-hidden="true" />
        {addLabel}
      </Button>
    </fieldset>
  )
}

export function ReplyChecksEditor({
  json,
  headers,
  onJson,
  onHeaders,
}: {
  json: CheckDraft[]
  headers: CheckDraft[]
  onJson: (next: CheckDraft[]) => void
  onHeaders: (next: CheckDraft[]) => void
}) {
  const { t } = useTranslation('monitors')
  return (
    <div className="basis-full space-y-3">
      <CheckList
        title={t('form.checks.jsonTitle')}
        keyLabel={t('form.checks.path')}
        keyPlaceholder="data.items.0.id"
        keyMaxLength={200}
        addLabel={t('form.checks.addJson')}
        checks={json}
        onChange={onJson}
      />
      <CheckList
        title={t('form.checks.headerTitle')}
        keyLabel={t('form.checks.headerName')}
        keyPlaceholder="Cache-Control"
        addLabel={t('form.checks.addHeader')}
        checks={headers}
        onChange={onHeaders}
      />
      {json.length || headers.length ? (
        <p className="text-xs text-muted-foreground">
          {t('form.checks.noSecrets')}
        </p>
      ) : null}
    </div>
  )
}

// ref: 9d145a7144d6
