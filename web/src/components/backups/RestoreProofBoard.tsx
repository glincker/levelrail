import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatRelativeTime } from '../../lib/relativeTime'
import type { ProofTile, ProofTileState } from './proofTiles'

const SLOTS = Number(import.meta.env.VITE_RESTORE_PROOF_BOARD_SLOTS) || 8

const VARIANT = {
  no_backup: 'destructive',
  failed: 'destructive',
  never: 'warning',
  stale: 'warning',
  off_server: 'muted',
  fresh: 'success',
} as const satisfies Record<ProofTileState, string>

/** RestoreProofBoard shows what can be restored and when each was last proven. */
export function RestoreProofBoard({ tiles }: { tiles: ProofTile[] }) {
  const { t } = useTranslation('backupOffServer')
  if (tiles.length === 0) return null
  const extra = tiles.length - SLOTS

  function status(tile: ProofTile) {
    const when = tile.lastDrillAt ? formatRelativeTime(tile.lastDrillAt) : ''
    switch (tile.state) {
      case 'no_backup':
        return t('restoreProof.noBackup')
      case 'off_server':
        return t('restoreProof.offServer')
      case 'never':
        return t('restoreProof.never')
      case 'failed':
        return t('restoreProof.failed', { when })
      default:
        return t('restoreProof.tested', { when })
    }
  }

  return (
    <ul
      aria-label={t('restoreProof.board')}
      className="flex min-w-0 flex-wrap gap-2"
    >
      {tiles.slice(0, SLOTS).map((tile) => (
        <li
          key={tile.key}
          className="flex max-w-full min-w-0 items-center gap-2 rounded-md border border-border px-2 py-1"
        >
          <TruncatedText
            as="span"
            text={tile.label}
            className="max-w-48 text-sm font-medium"
          />
          <Badge variant={VARIANT[tile.state]}>{status(tile)}</Badge>
        </li>
      ))}
      {extra > 0 ? (
        <li className="self-center">
          <a
            href="#coverage-list"
            className="text-sm text-muted-foreground underline-offset-4 hover:underline"
          >
            {t('restoreProof.extra', { count: extra })}
          </a>
        </li>
      ) : null}
    </ul>
  )
}

// ref: eee2b8d1c746
