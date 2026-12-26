import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { LoadError } from '../LoadError'
import {
  Card,
  CardAction,
  CardContent,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import {
  useBulkRenewNodeCerts,
  useNodeCertFleet,
  type NodeCertBulkRenew,
} from '../../queries/nodeCertFleet'

const STATE_VARIANT: Record<
  string,
  'success' | 'warning' | 'destructive' | 'muted'
> = {
  ok: 'success',
  expiring: 'warning',
  critical: 'destructive',
  expired: 'destructive',
  revoked: 'destructive',
  unknown: 'muted',
}

// Hidden for a fleet with no remote nodes and no CA row to show.
export function NodeCertificatesCard({
  hasRemote = false,
}: Readonly<{ hasRemote?: boolean }>) {
  const { t } = useTranslation(['nodes', 'nodeCapacity'])
  const { data, isPending, error, refetch } = useNodeCertFleet()
  const renew = useBulkRenewNodeCerts()
  const [preview, setPreview] = useState<NodeCertBulkRenew | null>(null)
  // Reserve the slot while loading so the row beside it does not reflow.
  if (isPending) {
    // A single server fleet has no certificates, so it gets no placeholder flash.
    if (!hasRemote) return null
    return (
      <div
        aria-hidden="true"
        className="min-h-44 self-stretch rounded-(--glinr-radius-card) bg-muted/30 motion-safe:animate-pulse"
      />
    )
  }
  if (error && !data && hasRemote) {
    return (
      <Card id="node-certificates">
        <CardContent>
          <LoadError
            title={t('nodeCapacity:problems.certsLoadFailed')}
            error={error}
            onRetry={() => void refetch()}
          />
        </CardContent>
      </Card>
    )
  }
  if (!data || data.certificates.length === 0) return null

  const due = data.certificates.filter(
    (c) =>
      c.kind === 'node' &&
      c.renewal_state !== 'ok' &&
      c.state !== 'expired' &&
      c.state !== 'revoked',
  ).length
  const planned = preview?.items.filter((i) => i.action === 'would_renew') ?? []

  return (
    <Card id="node-certificates">
      <CardHeader>
        <CardTitle>{t('certs.title')}</CardTitle>
        {due > 0 && !preview && (
          <CardAction>
            <Button
              size="sm"
              variant="outline"
              disabled={renew.isPending}
              onClick={() => renew.mutate(true, { onSuccess: setPreview })}
            >
              {t('certs.renewExpiring', { n: due })}
            </Button>
          </CardAction>
        )}
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {preview && (
          <Alert variant="info" role="status" className="gap-2">
            <p>
              {preview.dry_run
                ? t('certs.previewIntro', { n: planned.length })
                : t('certs.applied', { n: preview.requested })}
            </p>
            <ul className="list-disc pl-5 text-muted-foreground">
              {preview.items.map((i) => (
                <li key={i.node_id}>
                  {i.name}: {t(`certs.action.${i.action}`)}
                  {i.reason ? ` (${i.reason})` : ''}
                </li>
              ))}
            </ul>
            <div className="flex gap-2">
              {preview.dry_run && planned.length > 0 && (
                <Button
                  size="sm"
                  disabled={renew.isPending}
                  onClick={() => renew.mutate(false, { onSuccess: setPreview })}
                >
                  {t('certs.apply')}
                </Button>
              )}
              <Button
                size="sm"
                variant="ghost"
                onClick={() => setPreview(null)}
              >
                {t('certs.close')}
              </Button>
            </div>
          </Alert>
        )}
        <Table aria-label={t('certs.title')}>
          <TableHeader>
            <TableRow>
              <TableHead>{t('certs.name')}</TableHead>
              <TableHead>{t('certs.state')}</TableHead>
              <TableHead>{t('certs.daysLeft')}</TableHead>
              <TableHead>{t('certs.renewal')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {data.certificates.map((c) => (
              <TableRow key={`${c.kind}:${c.node_id ?? 'ca'}`}>
                <TableCell>
                  {c.kind === 'ca' ? t('certs.ca') : c.name}
                </TableCell>
                <TableCell>
                  <Badge variant={STATE_VARIANT[c.state] ?? 'muted'}>
                    {c.state}
                  </Badge>
                </TableCell>
                <TableCell>{c.days_remaining ?? '-'}</TableCell>
                <TableCell>
                  {t(`certs.renewalState.${c.renewal_state}`)}
                  {c.renewal_state === 'failing' && c.node_id ? (
                    // The node page carries the agent's last renewal error.
                    <Link
                      to="/nodes/$id"
                      params={{ id: c.node_id }}
                      className="block text-destructive underline underline-offset-2 max-sm:min-h-8"
                    >
                      {t('nodeCapacity:problems.certsWhy', {
                        count: c.consecutive_failures ?? 1,
                      })}
                    </Link>
                  ) : null}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  )
}

// ref: a746be8f2d50
