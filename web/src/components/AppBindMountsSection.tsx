import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { FolderGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { DataTableCard } from '@/components/ui/data-table-card'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import type { AppBindMount } from '../types/appDetail'

function columns(
  tFiles: TFunction<'appFiles', 'volumes.bindMounts'>,
): ResponsiveColumn<AppBindMount>[] {
  return [
    {
      id: 'host',
      header: tFiles('hostPath'),
      primary: true,
      cell: (mount) => (
        <span className="inline-flex items-center gap-1.5 font-mono text-xs text-foreground">
          <FolderGlassIcon
            className="size-5 shrink-0 text-muted-foreground"
            aria-hidden="true"
          />
          <span className="min-w-0 break-all">{mount.host_path}</span>
        </span>
      ),
    },
    {
      id: 'container',
      header: tFiles('containerPath'),
      cell: (mount) => (
        <span className="font-mono text-xs break-all text-muted-foreground">
          {mount.container_path}
        </span>
      ),
    },
    {
      id: 'access',
      header: tFiles('access'),
      priority: 2,
      cell: (mount) => (
        <Badge variant={mount.read_only ? 'outline' : 'muted'}>
          {mount.read_only ? tFiles('readOnly') : tFiles('readWrite')}
        </Badge>
      ),
    },
  ]
}

// Read-only listing of an app's bind-mounted host directories
// (store.ServiceBindMount), the AppVolumeBackupsSection counterpart for
// bind mounts: unlike a named Docker volume, a bind mount has no backup
// mechanism through this platform (it's already a real path on the
// host, an operator's own backup tooling applies to it directly), so
// this only ever shows what's mounted, it never triggers anything.
// Bind mounts are only ever set through the compose-import path
// (CreateComposeFields' own bind-mount helper), root-ability-gated
// server-side (internal/api/apps_compose.go's handleDeployCompose), not
// editable here.
export function AppBindMountsSection({
  bindMounts,
}: {
  bindMounts: AppBindMount[] | undefined
}) {
  const { t } = useTranslation('common')
  const { t: tFiles } = useTranslation('appFiles', {
    keyPrefix: 'volumes.bindMounts',
  })
  if (!bindMounts || bindMounts.length === 0) {
    return null
  }

  return (
    <DataTableCard title={tFiles('title')}>
      <div className="p-(--glinr-card-pad)">
        <Alert>
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>
            {bindMounts.some((m) => !m.read_only)
              ? tFiles('warnWrite')
              : tFiles('warnRead')}
          </AlertDescription>
        </Alert>
      </div>
      <div className="border-t border-border">
        <ResponsiveTable
          flush
          rows={bindMounts}
          columns={columns(tFiles)}
          getRowId={(m) => m.host_path + m.container_path}
          ariaLabel={t('tableLabels.bindMounts')}
        />
      </div>
    </DataTableCard>
  )
}
