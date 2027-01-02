import { ArchiveGlassIcon } from '@thesvg/ui-react'
import { EngineMark } from '@/components/EngineMark'
import type { CoverageRow } from '../../../types/backupCoverage'

export function ResourceLogo({ row }: { row: CoverageRow }) {
  return row.kind === 'database' ? (
    <EngineMark engine={row.engine ?? ''} className="size-6 shrink-0" />
  ) : (
    <ArchiveGlassIcon className="size-6 shrink-0" aria-hidden="true" />
  )
}

// ref: cef7a284da75
