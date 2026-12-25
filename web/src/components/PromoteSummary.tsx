import { useQuery } from '@tanstack/react-query'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { deployAttemptsQueryOptions } from '../queries/deployAttempts'
import type { DeployAttempt } from '../types/deployAttempt'
import type { PromotePreviewResource } from '../types/promote'
import { unpinnedImage } from '../lib/imageDigest'

// The preview carries no commit, so it comes from the deploy that shipped this image; unknown stays blank.
function commitOf(attempts: DeployAttempt[] | undefined, image: string) {
  const match =
    attempts?.find((a) => a.live && a.image === image) ??
    attempts?.find((a) => a.status === 'succeeded' && a.image === image)
  return match?.commit_sha?.slice(0, 7)
}

function Change({
  label,
  from,
  to,
}: Readonly<{ label: string; from: string; to: string }>) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="flex min-w-0 flex-wrap items-center gap-1.5 font-mono text-xs break-all">
        <span className="text-muted-foreground">{from}</span>
        <span aria-hidden="true">&rarr;</span>
        <span className="text-foreground">{to}</span>
      </dd>
    </>
  )
}

export function PromoteSummary({
  preview,
}: Readonly<{ preview: PromotePreviewResource }>) {
  const tx = useUntypedNamespaceT('envDialogs')
  const source = useQuery(deployAttemptsQueryOptions(preview.source_app))
  const target = useQuery(deployAttemptsQueryOptions(preview.target_app))
  const incoming = commitOf(source.data, preview.from.image)
  const running = commitOf(target.data, preview.to.image)
  const d = preview.diff
  const groups = [
    { id: 'envAdd', keys: d?.env_added },
    { id: 'envRemove', keys: d?.env_removed },
    { id: 'envDiffer', keys: d?.env_changed },
    { id: 'secretSource', keys: d?.secret_keys_added },
    { id: 'secretTarget', keys: d?.secret_keys_removed },
  ].filter((g) => (g.keys?.length ?? 0) > 0)
  const none = tx('promote.noImage')

  return (
    <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
      <Change
        label={tx('promote.summaryImage')}
        from={preview.to.image ? unpinnedImage(preview.to.image) : none}
        to={unpinnedImage(preview.from.image)}
      />
      {incoming || running ? (
        <Change
          label={tx('promote.summaryCommit')}
          from={running ?? tx('promote.commitUnknown')}
          to={incoming ?? tx('promote.commitUnknown')}
        />
      ) : null}
      {groups.map((g) => (
        <div key={g.id} className="col-span-2 grid grid-cols-subgrid">
          <dt className="text-muted-foreground">{tx(`promote.${g.id}`)}</dt>
          <dd className="font-mono text-xs break-all">{g.keys?.join(', ')}</dd>
        </div>
      ))}
      {d && groups.length === 0 ? (
        <dd className="col-span-2 text-muted-foreground">
          {tx('promote.envSame')}
        </dd>
      ) : null}
    </dl>
  )
}

// ref: 371664350130
