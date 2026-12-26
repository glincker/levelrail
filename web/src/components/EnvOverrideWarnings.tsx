import type { EnvWarning } from '../queries/appPreviewEnv'

// Save warnings are non-blocking: the value is stored, the server only flags it.
export function EnvOverrideWarnings({ warnings }: { warnings?: EnvWarning[] }) {
  if (!warnings?.length) return null
  return (
    <ul role="status" className="mt-3 space-y-1 text-xs text-tone-warning">
      {warnings.map((w) => (
        <li key={`${w.key} ${w.code}`}>
          <span className="font-mono">{w.key}</span>: {w.message}
        </li>
      ))}
    </ul>
  )
}

// ref: 31e57bb61fc0
