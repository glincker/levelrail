import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { LoadError } from './LoadError'
import { useDatabaseEnginesOptional } from '../queries/databaseEngines'
import type { QuickDatabaseProblem } from '../lib/quickDatabase'

export function QuickDatabaseFields({
  engine,
  name,
  problem,
  disabled,
  onEngineChange,
  onNameChange,
}: {
  engine: string
  name: string
  problem: QuickDatabaseProblem | null
  disabled?: boolean
  onEngineChange: (engine: string) => void
  onNameChange: (name: string) => void
}) {
  const { t } = useTranslation('quickDatabase')
  const id = useId()
  const engineList = useDatabaseEnginesOptional()
  const engines = engineList.data ?? []
  return (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
      <Field>
        <FieldLabel htmlFor={`${id}-engine`}>{t('engine')}</FieldLabel>
        <Select
          value={engine}
          disabled={disabled}
          onValueChange={(value) => {
            if (value) onEngineChange(value)
          }}
        >
          <SelectTrigger
            id={`${id}-engine`}
            className="w-full"
            aria-busy={engineList.isLoading}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {engines.map((e) => (
              <SelectItem key={e.id} value={e.id}>
                {e.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {engineList.isError && engineList.data === undefined ? (
          <LoadError
            error={engineList.error}
            onRetry={() => void engineList.refetch()}
          />
        ) : null}
      </Field>
      <Field>
        <FieldLabel htmlFor={`${id}-name`}>{t('name')}</FieldLabel>
        <Input
          id={`${id}-name`}
          className="font-mono"
          disabled={disabled}
          aria-invalid={problem !== null && name !== ''}
          value={name}
          onChange={(e) => {
            onNameChange(e.target.value)
          }}
        />
        {problem && name !== '' ? (
          <FieldError>{t(`problem.${problem}`)}</FieldError>
        ) : null}
      </Field>
    </div>
  )
}

// ref: c5f1c3116fa1
