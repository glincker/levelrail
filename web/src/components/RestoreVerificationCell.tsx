import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import {
  useRestoreVerification,
  useVerifyRestore,
} from '../queries/restoreVerification'
import type { RestoreChecksumState } from '../queries/restoreVerification'
import { ClipReveal } from '@/components/ui/ClipReveal'

const CHECKSUM_KEYS = {
  matched: 'checksum.matched',
  mismatch: 'checksum.mismatch',
  unchecked: 'checksum.unchecked',
} as const satisfies Record<RestoreChecksumState, string>

const CHECKSUM_VARIANT = {
  matched: 'success',
  mismatch: 'destructive',
  unchecked: 'muted',
} as const satisfies Record<RestoreChecksumState, string>

// Report of the post-restore check: verdict, checksum, probe counts and timing.
export function RestoreVerificationCell({
  databaseName,
  restoreId,
  finished,
}: Readonly<{ databaseName: string; restoreId: string; finished: boolean }>) {
  const { t } = useTranslation('restoreVerification')
  const { t: tr } = useTranslation('restoreReverify')
  const { can } = useAbilities()
  const [replacing, setReplacing] = useState<string | null>(null)
  const verify = useVerifyRestore(databaseName, restoreId)
  const { data, isLoading, error } = useRestoreVerification(
    databaseName,
    restoreId,
    finished,
    replacing,
  )
  if (!finished) return <span className="text-muted-foreground">-</span>
  if (isLoading) return <span className="text-muted-foreground">...</span>
  if (error) {
    return <span className="text-xs text-destructive">{error.message}</span>
  }
  const running =
    verify.isPending ||
    (replacing !== null && (data?.created_at ?? '') === replacing)
  const again = can('write') ? (
    <div className="flex flex-col items-start gap-1">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={running}
        onClick={() =>
          verify.mutate(undefined, {
            onSuccess: () => setReplacing(data?.created_at ?? ''),
          })
        }
      >
        {running ? tr('verifying') : tr('again')}
      </Button>
      {verify.error ? (
        <span role="alert" className="text-xs text-destructive">
          {verify.error.message}
        </span>
      ) : null}
    </div>
  ) : null
  if (!data) {
    return (
      <div className="flex min-w-0 flex-col items-start gap-1">
        <span className="text-xs text-muted-foreground">{t('none')}</span>
        {again}
      </div>
    )
  }
  const probed = data.table_count >= 0
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <div className="flex flex-wrap items-center gap-1.5">
        <Badge variant={data.verdict === 'pass' ? 'success' : 'destructive'}>
          {data.verdict === 'pass' ? t('pass') : t('fail')}
        </Badge>
        <Badge variant={CHECKSUM_VARIANT[data.checksum_state]}>
          {t(CHECKSUM_KEYS[data.checksum_state])}
        </Badge>
        <span className="text-xs text-muted-foreground tabular-nums">
          {probed
            ? t('probe', { tables: data.table_count, rows: data.row_estimate })
            : t('noProbe')}
          {' · '}
          {t('duration', { ms: data.duration_ms })}
        </span>
      </div>
      {data.verdict === 'fail' && data.reason ? (
        <span className="max-w-[24rem] truncate text-xs text-destructive">
          <ClipReveal text={data.reason} />
          {data.reason}
        </span>
      ) : null}
      {again}
    </div>
  )
}

// ref: 5a6df73950ee
