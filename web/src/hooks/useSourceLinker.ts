import { useQuery } from '@tanstack/react-query'
import { sourceLink } from '../lib/sourceLinks'
import { deployDetailQueryOptions } from '../queries/deployDetail'
import { gitSourceQueryOptions } from '../queries/gitSources'
import type { ErrorFrame } from '../types/errorTracking'

/** Frame links for the commit that deployId ran. Null everywhere until both are known. */
export function useSourceLinker(app: string, deployId: string | undefined) {
  const enabled = Boolean(deployId)
  const source = useQuery({ ...gitSourceQueryOptions(app), enabled })
  const deploy = useQuery({
    ...deployDetailQueryOptions(app, deployId ?? ''),
    enabled,
  })
  const repoUrl = source.data?.repo_url
  const commit = deploy.data?.commit_sha
  return (frame: ErrorFrame): string | null =>
    repoUrl && commit
      ? sourceLink(
          {
            repoUrl,
            commit,
            provider: source.data?.connection?.provider,
            baseDirectory: source.data?.base_directory,
          },
          frame,
        )
      : null
}

// ref: d145348ce1b3
