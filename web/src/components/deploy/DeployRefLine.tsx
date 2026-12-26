import { useQuery } from '@tanstack/react-query'
import { deployAttemptsQueryOptions } from '../../queries/deployAttempts'
import { commitSubject } from '../../lib/deploymentPresentation'
import { releaseLabel } from '../../lib/releaseLabel'
import { RelativeTime } from '../kit/RelativeTime'

/** Names a past deploy by release, commit subject and age; renders nothing when it is not in the loaded history. */
export function DeployRefLine({
  appName,
  deployId,
  label,
  enabled = true,
}: Readonly<{
  appName: string
  deployId: string | undefined
  label?: string
  enabled?: boolean
}>) {
  const { data } = useQuery({
    ...deployAttemptsQueryOptions(appName),
    enabled: enabled && Boolean(deployId),
  })
  const attempt = Array.isArray(data)
    ? data.find((a) => a.id === deployId)
    : undefined
  if (!attempt) return null
  return (
    <p className="flex min-w-0 flex-wrap items-baseline gap-x-2 text-xs text-muted-foreground">
      {label ? <span>{label}</span> : null}
      <span className="font-mono">{releaseLabel(attempt)}</span>
      {attempt.commit_message ? (
        <span className="min-w-0 break-words text-foreground">
          {commitSubject(attempt.commit_message)}
        </span>
      ) : null}
      <RelativeTime at={attempt.started_at} />
    </p>
  )
}

// ref: 9e21ac6792b0
