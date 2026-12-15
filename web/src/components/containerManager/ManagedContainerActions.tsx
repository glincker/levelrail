import { useQuery } from '@tanstack/react-query'
import { FolderGlassIcon, TerminalGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useIsRoot } from '@/hooks/useIsRoot'
import { execAccessQueryOptions } from '@/queries/execAccess'

// Terminal and file browser are root only and need the app's exec access on,
// the same two gates the server enforces; hiding is convenience, not security.
export function ManagedContainerActions({
  app,
  running,
  onTerminal,
  onFiles,
}: {
  app: string
  running: boolean
  onTerminal: (app: string) => void
  onFiles: (app: string) => void
}) {
  const t = useUntypedNamespaceT('containerManager')
  const isRoot = useIsRoot()
  const access = useQuery({
    ...execAccessQueryOptions(app),
    enabled: isRoot && running,
  })
  if (!isRoot || !running || access.data?.enabled !== true) return null
  return (
    <span className="flex gap-1">
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={t('actions.terminal', { name: app })}
        onClick={() => onTerminal(app)}
      >
        <TerminalGlassIcon size="1.4em" />
      </Button>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={t('actions.files', { name: app })}
        onClick={() => onFiles(app)}
      >
        <FolderGlassIcon size="1.4em" />
      </Button>
    </span>
  )
}

// ref: 3bef17cfad42
