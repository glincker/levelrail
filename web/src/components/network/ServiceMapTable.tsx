import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { NetworkGlassIcon } from '@thesvg/ui-react'
import { EmptyState } from '@/components/ui/empty-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import type { ServiceMap, ServiceMapEdge } from '../../types/serviceMap'

const STATE_VARIANT = {
  ok: 'success',
  errors: 'destructive',
  unknown: 'outline',
} as const

function AppLink({ name }: { name: string }) {
  return (
    <Link to="/apps/$name" params={{ name }} className="hover:underline">
      {name}
    </Link>
  )
}

export function ServiceMapTable({ map }: { map: ServiceMap }) {
  const { t, i18n } = useTranslation('network')
  const percent = new Intl.NumberFormat(i18n.language, {
    style: 'percent',
    maximumFractionDigits: 1,
  })
  const number = new Intl.NumberFormat(i18n.language, {
    maximumFractionDigits: 1,
  })
  const row = (e: ServiceMapEdge) => (
    <TableRow key={`${e.from}>${e.to}`}>
      <TableCell>
        <AppLink name={e.from} />
      </TableCell>
      <TableCell>
        <AppLink name={e.to} />
      </TableCell>
      <TableCell className="text-right">{number.format(e.calls)}</TableCell>
      <TableCell className="text-right">
        {percent.format(e.error_share)}
      </TableCell>
      <TableCell className="text-right">{number.format(e.p95_ms)} ms</TableCell>
      <TableCell>
        <Badge variant={STATE_VARIANT[e.state]}>
          {t(`serviceMap.state.${e.state}`)}
        </Badge>
      </TableCell>
    </TableRow>
  )

  return (
    <div className="flex min-w-0 flex-col gap-3">
      {map.truncated ? (
        <Alert>
          <AlertDescription>
            {t('serviceMap.truncated', {
              limit: number.format(map.span_limit),
            })}
          </AlertDescription>
        </Alert>
      ) : null}
      {map.edges.length === 0 ? (
        <EmptyState
          compact
          icon={<NetworkGlassIcon size="1.4em" />}
          title={t('serviceMap.empty')}
        />
      ) : (
        <div className="overflow-x-auto">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('serviceMap.from')}</TableHead>
                <TableHead>{t('serviceMap.to')}</TableHead>
                <TableHead className="text-right">
                  {t('serviceMap.calls')}
                </TableHead>
                <TableHead className="text-right">
                  {t('serviceMap.errorShare')}
                </TableHead>
                <TableHead className="text-right">
                  {t('serviceMap.p95')}
                </TableHead>
                <TableHead>{t('serviceMap.stateLabel')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>{map.edges.map(row)}</TableBody>
          </Table>
        </div>
      )}
      <p className="text-xs text-muted-foreground">{t('serviceMap.note')}</p>
    </div>
  )
}

// ref: 6a5dff23bdce
