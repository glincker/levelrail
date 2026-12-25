import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { FieldError } from '@/components/ui/field'
import { appNameMessage, appNameProblem, suggestAppName } from '../lib/appName'

// Live name rules with a one click fix, shown before submit.
export function AppNameHint({
  value,
  onUse,
}: {
  value: string
  onUse: (name: string) => void
}) {
  const { t } = useTranslation('newApp')
  const problem = appNameProblem(value)
  if (!problem) return null
  const suggestion = suggestAppName(value)
  return (
    <div className="flex flex-wrap items-center gap-2">
      <FieldError>{appNameMessage(problem)}</FieldError>
      {suggestion && appNameProblem(suggestion) === null ? (
        <Button
          type="button"
          size="xs"
          variant="outline"
          onClick={() => {
            onUse(suggestion)
          }}
        >
          {t('fields.nameUse', { name: suggestion })}
        </Button>
      ) : null}
    </div>
  )
}
