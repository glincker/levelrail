import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon, NetworkGlassIcon } from '@thesvg/ui-react'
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
import { saveCsvText } from '@/lib/csvExport'
import {
  useNetworkRegister,
  type RegisterAddress,
  type RegisterOwner,
} from '@/queries/networkRegister'
import { filterRegister, registerCsv } from './NetworkRegisterData'

const LINK = 'underline underline-offset-2'

function OwnerLink({ owner }: Readonly<{ owner: RegisterOwner }>) {
  if (owner.kind === 'server') {
    return (
      <Link to="/nodes/$id" params={{ id: owner.id }} className={LINK}>
        {owner.name}
      </Link>
    )
  }
  return (
    <Link to={owner.kind === 'gear' ? '/homelab' : '/nodes'} className={LINK}>
      {owner.name}
    </Link>
  )
}

function Owners({ row }: Readonly<{ row: RegisterAddress }>) {
  if (!row.owner_refs?.length) return row.owners.join(', ')
  return (
    <div className="flex flex-wrap gap-x-3 gap-y-1">
      {row.owner_refs.map((o) => (
        <OwnerLink key={`${o.kind}/${o.id}/${o.name}`} owner={o} />
      ))}
    </div>
  )
}

export function NetworkRegisterPage() {
  const { t } = useTranslation('networkRegister')
  const isRoot = useIsRoot()
  const { data, isPending, error } = useNetworkRegister(isRoot)
  const [query, setQuery] = useState('')
  const [conflictsOnly, setConflictsOnly] = useState(false)
  const shown = filterRegister(
    data ?? { addresses: [], ports: [] },
    query,
    conflictsOnly,
  )
  const conflicts =
    (data?.addresses.filter((a) => a.conflict).length ?? 0) +
    (data?.ports.filter((p) => p.conflict).length ?? 0)
  const nothing = shown.addresses.length === 0 && shown.ports.length === 0

  return (
    <PageTemplate
      title={t('title')}
      banner={
        <TabPageHeader
          icon={<NetworkGlassIcon size="1.4em" />}
          title={t('title')}
          description={t('description')}
          actions={
            <>
              <Button
                size="sm"
                variant="ghost"
                render={<Link to="/nodes/inventory" />}
              >
                {t('inventory')}
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={nothing}
                onClick={() =>
                  saveCsvText('network-register.csv', registerCsv(shown))
                }
              >
                <DownloadGlassIcon size="1.4em" />
                {t('exportCsv')}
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
        <div className="space-y-4">
          <p role="status" className="text-sm font-medium">
            {conflicts > 0
              ? t('conflicts', { count: conflicts })
              : t('noConflicts')}
          </p>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              type="search"
              aria-label={t('filter')}
              placeholder={t('filter')}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              className="max-w-sm"
            />
            {conflicts > 0 || conflictsOnly ? (
              <Button
                size="sm"
                variant={conflictsOnly ? 'default' : 'outline'}
                aria-pressed={conflictsOnly}
                onClick={() => setConflictsOnly((v) => !v)}
              >
                {t('conflictsOnly')}
              </Button>
            ) : null}
          </div>
          <Card className="overflow-x-auto">
            <h2 className="px-4 pt-3 font-semibold">{t('addresses')}</h2>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('col.address')}</TableHead>
                  <TableHead>{t('col.scope')}</TableHead>
                  <TableHead>{t('col.source')}</TableHead>
                  <TableHead>{t('col.owner')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {shown.addresses.map((a) => (
                  <TableRow key={a.address}>
                    <TableCell className="font-mono">
                      {a.address}{' '}
                      {a.conflict && (
                        <Badge variant="destructive">{t('conflict')}</Badge>
                      )}
                    </TableCell>
                    <TableCell>{t(`scope.${a.scope}`)}</TableCell>
                    <TableCell>
                      {a.sources.map((s) => t(`source.${s}`)).join(', ')}
                    </TableCell>
                    <TableCell>
                      <Owners row={a} />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Card>
          <Card className="overflow-x-auto">
            <h2 className="px-4 pt-3 font-semibold">{t('ports')}</h2>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('col.server')}</TableHead>
                  <TableHead>{t('col.port')}</TableHead>
                  <TableHead>{t('col.app')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {shown.ports.map((p) => (
                  <TableRow
                    key={`${p.server}/${p.port}/${p.protocol}/${p.app}`}
                  >
                    <TableCell>
                      {p.server_id ? (
                        <Link
                          to="/nodes/$id"
                          params={{ id: p.server_id }}
                          className={LINK}
                        >
                          {p.server || t('thisServer')}
                        </Link>
                      ) : (
                        p.server || t('thisServer')
                      )}
                    </TableCell>
                    <TableCell className="font-mono">
                      {p.port}/{p.protocol}{' '}
                      {p.conflict && (
                        <Badge variant="destructive">{t('conflict')}</Badge>
                      )}
                    </TableCell>
                    <TableCell>
                      <Link
                        to="/apps/$name"
                        params={{ name: p.app }}
                        className={LINK}
                      >
                        {p.app}
                      </Link>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Card>
        </div>
      )}
    </PageTemplate>
  )
}

// ref: ab4af034f985
