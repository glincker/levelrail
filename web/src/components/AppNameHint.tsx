import { Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { FieldError } from '@/components/ui/field'
import {
  APP_NAME_MESSAGE_KEYS,
  appNameProblem,
  suggestAppName,
  type AppNameProblem,
} from '../lib/appName'

// Live name rules with a one click fix, shown before submit.
export function AppNameHint(props: HintProps) {
  const problem = appNameProblem(props.value)
  if (!problem) return null
  // Own boundary: loading the strings must not blank the surrounding form.
  return (
    <Suspense fallback={null}>
      <Hint {...props} problem={problem} />
    </Suspense>
  )
}

interface HintProps {
  value: string
  onUse: (name: string) => void
}

function Hint({
  value,
  onUse,
  problem,
}: HintProps & { problem: AppNameProblem }) {
  const { t } = useTranslation('newApp')
  const suggestion = suggestAppName(value)
  return (
    <div className="flex flex-wrap items-center gap-2">
      <FieldError>{t(APP_NAME_MESSAGE_KEYS[problem])}</FieldError>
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
