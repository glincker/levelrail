import { CommitGraphGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useDeployDetail } from '../../queries/deployDetail'
import { useDeployDetailT } from './useDeployDetailT'

/** DeployProvenanceLine shows who built the image and from which commit, when an attestation exists. */
export function DeployProvenanceLine({
  appName,
  deployId,
}: {
  appName: string
  deployId: string
}) {
  const { t } = useDeployDetailT()
  const { data } = useDeployDetail(appName, deployId, true)
  const p = data?.provenance
  if (!p?.commit) return null
  const commit = p.commit.slice(0, 12)
  const mismatch = p.match === false
  return (
    <div className="space-y-1 text-sm text-muted-foreground">
      <p
        className="flex items-center gap-2"
        title={p.source_uri ?? t('provenance.unsigned')}
      >
        <CommitGraphGlassIcon className="size-5 shrink-0" aria-hidden="true" />
        <span>
          {p.builder
            ? t('provenance.line', { builder: p.builder, commit })
            : t('provenance.lineNoBuilder', { commit })}
        </span>
      </p>
      {mismatch ? (
        <p className="flex items-center gap-2 text-tone-warning">
          <TriangleAlertGlassIcon
            className="size-5 shrink-0"
            aria-hidden="true"
          />
          {t('provenance.mismatch', {
            attested: commit,
            deployed: (data?.commit_sha ?? '').slice(0, 12),
          })}
        </p>
      ) : null}
    </div>
  )
}

// ref: 28907a584de8
