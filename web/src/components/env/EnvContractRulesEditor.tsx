import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import {
  CONTRACT_FORMATS,
  buildFormat,
  formatEnumOptions,
  formatName,
  ruleProblems,
} from '../../lib/envContract'
import type { EnvContractRule } from '../../queries/envContract'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'

export interface EnvContractRulesEditorProps {
  rules: EnvContractRule[]
  saving: boolean
  onSave: (rules: EnvContractRule[]) => void
  onCancel: () => void
}

const ENUM_EXAMPLE = 'debug,info,warn'

// Stable row identity while editing; rules have no id of their own.
let draftSeq = 0

type DraftRule = EnvContractRule & { id: number }

const NEW_RULE: EnvContractRule = {
  key: '',
  required: true,
  format: '',
  secret: false,
  source: 'manual',
}

export function EnvContractRulesEditor({
  rules,
  saving,
  onSave,
  onCancel,
}: EnvContractRulesEditorProps) {
  const { t } = useTranslation('envContract')
  const [draft, setDraft] = useState<DraftRule[]>(() =>
    rules.map((r) => ({ ...r, id: ++draftSeq })),
  )
  const problems = ruleProblems(draft)

  const patch = (i: number, next: Partial<DraftRule>) => {
    setDraft((d) => d.map((r, j) => (j === i ? { ...r, ...next } : r)))
  }

  return (
    <form
      className="space-y-3"
      aria-label={t('edit.title')}
      onSubmit={(e) => {
        e.preventDefault()
        if (problems.size > 0) return
        onSave(
          draft.map((r) => ({
            key: r.key.trim(),
            required: r.required,
            format: r.format,
            secret: r.secret,
            source: r.source,
          })),
        )
      }}
    >
      {draft.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('edit.empty')}</p>
      ) : null}
      <ul className="space-y-2">
        {draft.map((r, i) => {
          const problem = problems.get(i)
          const name = formatName(r.format)
          const errId = `contract-rule-err-${String(i)}`
          return (
            <li
              key={r.id}
              className="grid gap-2 sm:grid-cols-[minmax(0,14rem)_9rem_minmax(0,1fr)_auto_auto_auto] sm:items-center"
            >
              <Input
                aria-label={t('edit.key')}
                className="font-mono"
                spellCheck={false}
                placeholder="DATABASE_URL"
                value={r.key}
                aria-invalid={problem === 'key' || problem === 'duplicate'}
                aria-describedby={problem ? errId : undefined}
                onChange={(e) => {
                  patch(i, { key: e.target.value })
                }}
              />
              <NativeSelect
                aria-label={t('edit.format')}
                value={name}
                onChange={(e) => {
                  patch(i, {
                    format: buildFormat(
                      e.target.value,
                      formatEnumOptions(r.format),
                    ),
                  })
                }}
              >
                <option value="">{t('formats.any')}</option>
                {CONTRACT_FORMATS.map((f) => (
                  <option key={f} value={f}>
                    {t(`formats.${f}`)}
                  </option>
                ))}
              </NativeSelect>
              {name === 'enum' ? (
                <Input
                  aria-label={t('edit.enumOptions')}
                  placeholder={ENUM_EXAMPLE}
                  className="font-mono"
                  value={formatEnumOptions(r.format)}
                  aria-invalid={problem === 'enum'}
                  aria-describedby={problem ? errId : undefined}
                  onChange={(e) => {
                    patch(i, { format: `enum:${e.target.value}` })
                  }}
                />
              ) : (
                <span aria-hidden className="hidden sm:block" />
              )}
              <label className="flex items-center gap-1.5 text-sm">
                <input
                  type="checkbox"
                  checked={r.required}
                  onChange={(e) => {
                    patch(i, { required: e.target.checked })
                  }}
                />
                {t('edit.required')}
              </label>
              <label className="flex items-center gap-1.5 text-sm">
                <input
                  type="checkbox"
                  checked={r.secret}
                  onChange={(e) => {
                    patch(i, { secret: e.target.checked })
                  }}
                />
                {t('edit.secret')}
              </label>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                aria-label={t('edit.remove', {
                  key: r.key || '#' + String(i + 1),
                })}
                onClick={() => {
                  setDraft((d) => d.filter((_, j) => j !== i))
                }}
              >
                <TrashGlassIcon size="1.4em" aria-hidden />
              </Button>
              {problem ? (
                <p
                  id={errId}
                  role="alert"
                  className="text-xs text-destructive sm:col-span-full"
                >
                  {t(`edit.problems.${problem}`)}
                </p>
              ) : null}
            </li>
          )
        })}
      </ul>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            setDraft((d) => [...d, { ...NEW_RULE, id: ++draftSeq }])
          }}
        >
          <PlusGlassIcon size="1.4em" aria-hidden />
          {t('edit.add')}
        </Button>
        <span className="flex-1" />
        <Button type="button" variant="ghost" size="sm" onClick={onCancel}>
          {t('edit.cancel')}
        </Button>
        <Button
          type="submit"
          size="sm"
          writeAction
          disabled={saving || problems.size > 0}
        >
          {saving ? t('edit.saving') : t('edit.save')}
        </Button>
      </div>
    </form>
  )
}
