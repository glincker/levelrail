import { useTranslation } from 'react-i18next'
import { Summary } from '@/components/ui/summary'
import type { DoctorCheck } from '../../queries/systemDoctor'

/** Server findings the Mac VM sets aside, closed until asked for. */
export function DoctorNotApplicable({
  checks,
}: {
  checks: readonly DoctorCheck[]
}) {
  const { t } = useTranslation('settings')
  if (checks.length === 0) return null
  return (
    <details className="text-sm">
      <Summary className="text-muted-foreground underline-offset-2 hover:underline">
        {t('doctorPage.notApplicable', { count: checks.length })}
      </Summary>
      <ul className="mt-2 space-y-1.5">
        {checks.map((c) => (
          <li key={c.code}>
            <span className="font-medium text-foreground">{c.name}</span>
            <span className="block text-xs text-muted-foreground">
              {c.message}
            </span>
          </li>
        ))}
      </ul>
    </details>
  )
}

// ref: 2b4e332a164a
