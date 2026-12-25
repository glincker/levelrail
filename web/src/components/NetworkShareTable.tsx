import { lazy, Suspense, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PlugGlassIcon } from '@thesvg/ui-react'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DeleteNetworkShareDialog } from './DeleteNetworkShareDialog'
import { EditNetworkShareDialog } from './EditNetworkShareDialog'
import { useShareTest } from './networkShares/useShareTest'
import type { NetworkShare } from '../types/networkShare'
import { formatDateTime } from '@/lib/formatDate'

const ChangePasswordDialog = lazy(
  () => import('./networkShares/ChangePasswordDialog'),
)

function formatDate(iso: string): string {
  return formatDateTime(new Date(iso))
}

function remoteAddress(share: NetworkShare): string {
  return share.protocol === 'nfs'
    ? `${share.host}:${share.remote_path}`
    : `//${share.host}${share.remote_path}`
}

function TestButton({ share }: { share: NetworkShare }) {
  const { t } = useTranslation('settings')
  const test = useShareTest()
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={test.isPending}
      onClick={() => {
        test.run(share.id, share.name)
      }}
    >
      <PlugGlassIcon className="size-5" aria-hidden="true" />
      {t(
        test.isPending
          ? 'networkSharesPage.test.running'
          : 'networkSharesPage.test.button',
      )}
    </Button>
  )
}

// A configured NFS/CIFS export with its test, edit and delete actions.
// No column for which services mount it: GET
// /api/v1/network-shares carries none of that, the same boundary
// RegistryCredentialTable draws for its own resource.
export function NetworkShareTable({ shares }: { shares: NetworkShare[] }) {
  const { t } = useTranslation('common')
  const { t: ts } = useTranslation('settings')
  const { t: te } = useTranslation('networkShareEdit')
  const [changing, setChanging] = useState(false)
  const columns = useMemo<ResponsiveColumn<NetworkShare>[]>(
    () => [
      {
        id: 'name',
        header: ts('networkSharesPage.table.name'),
        primary: true,
        cell: (s) => (
          <span className="font-medium text-foreground">{s.name}</span>
        ),
      },
      {
        id: 'protocol',
        header: ts('networkSharesPage.table.protocol'),
        priority: 2,
        cell: (s) => (
          <Badge variant="outline" className="uppercase">
            {s.protocol}
          </Badge>
        ),
      },
      {
        id: 'remote',
        header: ts('networkSharesPage.table.remote'),
        cell: (s) => (
          <span className="font-mono break-all text-muted-foreground">
            {remoteAddress(s)}
          </span>
        ),
      },
      {
        id: 'added',
        header: ts('networkSharesPage.table.added'),
        priority: 3,
        cell: (s) => (
          <span className="text-muted-foreground">
            {formatDate(s.created_at)}
          </span>
        ),
      },
    ],
    [ts],
  )

  return (
    <div className="grid gap-2">
      {shares.some((s) => s.protocol === 'cifs') ? (
        <Button
          type="button"
          variant="outline"
          size="sm"
          aria-haspopup="dialog"
          className="justify-self-end"
          onClick={() => {
            setChanging(true)
          }}
        >
          {te('change.button')}
        </Button>
      ) : null}
      <ResponsiveTable
        rows={shares}
        columns={columns}
        getRowId={(s) => s.id}
        ariaLabel={t('tableLabels.networkShares')}
        renderActions={(s) => (
          <span className="flex flex-wrap justify-end gap-2">
            <TestButton share={s} />
            <EditNetworkShareDialog share={s} />
            <DeleteNetworkShareDialog share={s} />
          </span>
        )}
      />
      {changing ? (
        <Suspense fallback={null}>
          <ChangePasswordDialog
            shares={shares}
            onClose={() => {
              setChanging(false)
            }}
          />
        </Suspense>
      ) : null}
    </div>
  )
}
