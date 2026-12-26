import { useTranslation } from 'react-i18next'
import type { NameProblem } from '../lib/formChecks'

export function FieldProblem({ problem }: { problem: NameProblem | null }) {
  const { t } = useTranslation('formChecks', { useSuspense: false })
  if (!problem) return null
  return (
    <p role="alert" className="text-xs text-destructive">
      {t(problem)}
    </p>
  )
}

// ref: f522ae8ce5b0
