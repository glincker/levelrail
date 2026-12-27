import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { TabPageHeader } from '@/components/ui/tab-page-header'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { useIsRoot } from '@/hooks/useIsRoot'
import { formatBytes } from '@/lib/format'
import { downloadCsv } from '@/lib/csvExport'
import {
  useNodeInventory,
  type NodeInventoryItem,
  type OSSupport,
} from '@/queries/nodeInventory'
import { filterInventory, inventoryRows } from './NodeInventoryData'

const SUPPORT_VARIANT: Record<
  OSSupport,
  'success' | 'warning' | 'destructive' | 'muted'
> = {
  supported: 'success',
  ending: 'warning',
  ended: 'destructive',
  unknown: 'muted',
}

function saveJson(items: NodeInventoryItem[]) {
  const url = URL.createObjectURL(
    new Blob([JSON.stringify(items, null, 2)], { type: 'application/json' }),
  )
  const a = document.createElement('a')
  a.href = url
  a.download = 'server-inventory.json'
  a.click()
  URL.revokeObjectURL(url)
}

export function NodeInventoryPage() {
  const { t } = useTranslation('nodeInventory')
  const isRoot = useIsRoot()
  const { data, isPending, error } = useNodeInventory(isRoot)
  const [query, setQuery] = useState('')
  const rows = filterInventory(data ?? [], query)
  const atRisk = (data ?? []).filter(
    (n) => n.os_support === 'ended' || n.os_support === 'ending',
  ).length
  const size = (v?: number) => (v ? formatBytes(v) : t('unknown'))

  return (
    <PageTemplate
      title={t('title')}
      banner={
        <TabPageHeader
          icon={<ServerGlassIcon size="1.4em" />}
          title={t('title')}
          description={t('description')}
          actions={
            <>
              <Button
                size="sm"
                variant="ghost"
                render={<Link to="/nodes/assets" />}
              >
                {t('assets')}
              </Button>
              <Button
                size="sm"
                variant="ghost"
                render={<Link to="/nodes/addresses" />}
              >
                {t('addresses')}
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={rows.length === 0}
                onClick={() =>
                  downloadCsv('server-inventory.csv', inventoryRows(rows))
                }
              >
                <DownloadGlassIcon size="1.4em" />
                {t('exportCsv')}
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={rows.length === 0}
                onClick={() => saveJson(rows)}
              >
                <DownloadGlassIcon size="1.4em" />
                {t('exportJson')}
              </Button>
            </>
          }
        />
      }
    >
      {!isRoot ? (
        <p className="text-sm text-muted-foreground">{t('rootOnly')}</p>
      ) : error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : isPending ? (
        <Skeleton className="h-40 w-full" />
      ) : (
        <div className="space-y-3">
          {atRisk > 0 && (
            <p role="status" className="text-sm font-medium">
              {t('eolWarning', { count: atRisk })}
            </p>
          )}
          <Input
            type="search"
            aria-label={t('filter')}
            placeholder={t('filter')}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="max-w-sm"
          />
          <Card className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('col.server')}</TableHead>
                  <TableHead>{t('col.os')}</TableHead>
                  <TableHead>{t('col.kernel')}</TableHead>
                  <TableHead>{t('col.cpu')}</TableHead>
                  <TableHead>{t('col.memory')}</TableHead>
                  <TableHead>{t('col.disk')}</TableHead>
                  <TableHead>{t('col.docker')}</TableHead>
                  <TableHead>{t('col.addresses')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((n) => (
                  <TableRow key={n.node_id}>
                    <TableCell>
                      <Link
                        to="/nodes/$id"
                        params={{ id: n.node_id }}
                        className="font-medium underline-offset-2 hover:underline"
                      >
                        {n.name}
                      </Link>
                      {!n.reported && (
                        <div className="text-xs text-muted-foreground">
                          {t('notReported')}
                        </div>
                      )}
                    </TableCell>
                    <TableCell>
                      <div>{n.os_name || n.os_id || t('unknown')}</div>
                      <Badge variant={SUPPORT_VARIANT[n.os_support]}>
                        {t(`support.${n.os_support}`, {
                          date: n.os_support_until ?? '',
                        })}
                      </Badge>
                    </TableCell>
                    <TableCell>
                      <div>{n.kernel || t('unknown')}</div>
                      <div className="text-xs text-muted-foreground">
                        {n.arch}
                      </div>
                    </TableCell>
                    <TableCell>{n.cpu_cores || t('unknown')}</TableCell>
                    <TableCell>{size(n.memory_total_bytes)}</TableCell>
                    <TableCell>
                      <div>{size(n.disk_total_bytes)}</div>
                      <div className="text-xs text-muted-foreground">
                        {n.disks?.join(', ')}
                      </div>
                    </TableCell>
                    <TableCell>{n.docker_version || t('unknown')}</TableCell>
                    <TableCell>
                      <div>{n.address}</div>
                      <div className="text-xs text-muted-foreground">
                        {n.mesh_address}
                      </div>
                      {n.interfaces?.map((i) => (
                        <div
                          key={i.name}
                          className="font-mono text-xs text-muted-foreground"
                        >
                          {i.name}: {i.addresses.join(', ')}
                        </div>
                      ))}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
            {rows.length === 0 && (
              <p className="p-4 text-sm text-muted-foreground">
                {data?.length ? t('noMatch') : t('empty')}
              </p>
            )}
          </Card>
        </div>
      )}
    </PageTemplate>
  )
}

// ref: 6c0f67d06a3d
