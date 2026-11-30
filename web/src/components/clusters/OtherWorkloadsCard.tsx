import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  TABLE_NUMERIC,
} from '@/components/ui/table'
import {
  useClusterNamespaces,
  useClusterWorkloads,
} from '../../queries/clusters'

// Read-only list of Deployments Levelrail did not create; there is no adopt or manage action.
export function OtherWorkloadsCard({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('clusters')
  const [namespace, setNamespace] = useState('')
  const namespaces = useClusterNamespaces(name, true)
  const workloads = useClusterWorkloads(name, namespace)
  const rows = workloads.data?.pages.flatMap((p) => p.workloads) ?? []
  const selectId = `k8s-workloads-ns-${name}`

  return (
    <section
      aria-label={t('workloads.title')}
      className="min-w-0 md:col-span-2"
    >
      <div className="mb-2 flex flex-wrap items-end justify-between gap-2">
        <div className="min-w-0">
          <h3 className="text-xs font-semibold text-muted-foreground uppercase">
            {t('workloads.title')}
          </h3>
          <p className="text-xs text-muted-foreground">
            {t('workloads.description')}
          </p>
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor={selectId}>{t('workloads.namespace')}</Label>
          <NativeSelect
            id={selectId}
            value={namespace}
            onChange={(e) => {
              setNamespace(e.target.value)
            }}
          >
            <option value="">{t('workloads.allNamespaces')}</option>
            {(namespaces.data ?? []).map((ns) => (
              <option key={ns.name} value={ns.name}>
                {ns.name}
              </option>
            ))}
          </NativeSelect>
        </div>
      </div>
      {workloads.isPending ? (
        <Skeleton className="h-5 w-48" />
      ) : workloads.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {t('workloads.error', { message: workloads.error.message })}
        </p>
      ) : rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('workloads.empty')}</p>
      ) : (
        <>
          <Table density="compact">
            <TableHeader>
              <TableRow>
                <TableHead>{t('workloads.colNamespace')}</TableHead>
                <TableHead>{t('workloads.colName')}</TableHead>
                <TableHead>{t('workloads.colImage')}</TableHead>
                <TableHead className={TABLE_NUMERIC}>
                  {t('workloads.colReady')}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((w) => (
                <TableRow key={`${w.namespace}/${w.name}`}>
                  <TableCell>{w.namespace}</TableCell>
                  <TableCell className="font-medium">{w.name}</TableCell>
                  <TableCell className="max-w-xs truncate">
                    {w.image}
                    {w.extra_containers > 0 ? (
                      <span className="ml-1 text-xs text-muted-foreground">
                        {t('workloads.extraContainers', {
                          n: w.extra_containers,
                        })}
                      </span>
                    ) : null}
                  </TableCell>
                  <TableCell className={TABLE_NUMERIC}>
                    {t('workloads.ready', {
                      ready: w.ready_replicas,
                      desired: w.desired_replicas,
                    })}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          {workloads.hasNextPage ? (
            <div className="flex justify-center py-2">
              <Button
                variant="outline"
                size="sm"
                disabled={workloads.isFetchingNextPage}
                onClick={() => {
                  void workloads.fetchNextPage()
                }}
              >
                {workloads.isFetchingNextPage
                  ? t('workloads.loading')
                  : t('workloads.loadMore')}
              </Button>
            </div>
          ) : null}
        </>
      )}
    </section>
  )
}
