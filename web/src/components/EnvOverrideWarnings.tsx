import { useTranslation } from 'react-i18next'
import { envWarningText } from '../lib/envWarningText'
import type { EnvWarning } from '../queries/appPreviewEnv'

// Save warnings are non-blocking: the value is stored, the server only flags it.
export function EnvOverrideWarnings({ warnings }: { warnings?: EnvWarning[] }) {
  const { t } = useTranslation('envEditor')
  if (!warnings?.length) return null
  return (
    <ul role="status" className="mt-3 space-y-1 text-xs text-tone-warning">
      {warnings.map((w) => (
        <li key={`${w.key} ${w.code}`}>
          <span className="font-mono">{w.key}</span>: {envWarningText(t, w)}
        </li>
      ))}
    </ul>
  )
}

// ref: 31e57bb61fc0
