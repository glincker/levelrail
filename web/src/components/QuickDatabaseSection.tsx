import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldLabel, FieldSectionLabel } from '@/components/ui/field'
import type {
  QuickDatabaseDraft,
  QuickDatabaseProblem,
} from '../lib/quickDatabase'
import { QuickDatabaseFields } from './QuickDatabaseFields'

export function QuickDatabaseSection({
  draft,
  name,
  problem,
  disabled,
  onChange,
}: {
  draft: QuickDatabaseDraft
  name: string
  problem: QuickDatabaseProblem | null
  disabled?: boolean
  onChange: (draft: QuickDatabaseDraft) => void
}) {
  const { t } = useTranslation('quickDatabase')
  const id = useId()
  return (
    <div className="space-y-3">
      <FieldSectionLabel>{t('section')}</FieldSectionLabel>
      <Field orientation="horizontal">
        <Checkbox
          id={id}
          checked={draft.enabled}
          disabled={disabled}
          onCheckedChange={(enabled) => {
            onChange({ ...draft, enabled })
          }}
        />
        <FieldLabel htmlFor={id}>{t('add')}</FieldLabel>
      </Field>
      {draft.enabled ? (
        <QuickDatabaseFields
          engine={draft.engine}
          name={name}
          problem={problem}
          disabled={disabled}
          onEngineChange={(engine) => {
            onChange({ ...draft, engine })
          }}
          onNameChange={(next) => {
            onChange({ ...draft, name: next })
          }}
        />
      ) : null}
    </div>
  )
}

// ref: 5a7506bc489d
