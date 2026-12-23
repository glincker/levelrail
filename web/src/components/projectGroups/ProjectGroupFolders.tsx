import { FolderGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import type { ProjectGroup } from '../../queries/projectGroups'
import { TruncatedText } from '@/components/ui/TruncatedText'

const MAX_FOLDERS = 4

// Folder chips on a wall card; collapsed groups still show their member count.
export function ProjectGroupFolders({ groups }: { groups: ProjectGroup[] }) {
  const t = useUntypedNamespaceT('canvas')
  if (groups.length === 0) return null
  const shown = groups.slice(0, MAX_FOLDERS)
  const rest = groups.length - shown.length
  return (
    <ul
      aria-label={t('wall.groups.listLabel')}
      className="flex min-w-0 flex-wrap gap-1.5"
    >
      {shown.map((g) => (
        <li
          key={g.id}
          className="inline-flex max-w-full items-center gap-1 rounded-md bg-muted/60 px-1.5 py-0.5 text-xs text-muted-foreground"
        >
          <FolderGlassIcon aria-hidden="true" className="size-3.5 shrink-0" />
          <TruncatedText as="span" text={g.name} className="truncate" />
          <span>{g.members.length}</span>
        </li>
      ))}
      {rest > 0 ? (
        <li className="text-xs text-muted-foreground">
          {t('wall.groups.more', { count: rest })}
        </li>
      ) : null}
    </ul>
  )
}

// ref: 2b6f05a008f9
