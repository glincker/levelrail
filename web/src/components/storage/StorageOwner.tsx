import { Link } from '@tanstack/react-router'
import { EngineMark } from '../EngineMark'
import { AppLogo } from '../apps/AppMetaChips'
import type { OwnerMarks } from './useOwnerMarks'
import { TruncatedText } from '@/components/ui/TruncatedText'

export function StorageOwner({
  app,
  database,
  marks,
}: {
  app: string | null
  database: string | null
  marks: OwnerMarks
}) {
  if (database) {
    return (
      <span className="flex min-w-0 items-center gap-1.5">
        <EngineMark
          engine={marks.engines.get(database) ?? ''}
          className="size-5 shrink-0"
        />
        <Link
          to="/databases/$name"
          params={{ name: database }}
          className="truncate hover:underline"
        >
          {database}
        </Link>
      </span>
    )
  }
  if (!app) return null
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <AppLogo image={marks.images.get(app) ?? ''} />
      <TruncatedText as="span" text={app} className="truncate" />
    </span>
  )
}

// ref: 2e321a88aebb
