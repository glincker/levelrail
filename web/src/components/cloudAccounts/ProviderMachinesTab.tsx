import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { StatusBadge } from '@/components/ui/status-badge'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { useCloudAccountActions } from '../../hooks/useCloudAccountActions'
import { instanceTone } from '../../lib/cloudInstances'
import { formatRelativeTime } from '../../lib/relativeTime'
import {
  useProviderMachinePower,
  useProviderMachines,
  useRefreshProviderMachines,
} from '../../queries/providerPool'
import type { ProviderMachine } from '../../types/providerPool'
import { AdoptMachineDialog } from './AdoptMachineDialog'
import { FirewallSyncDialog } from './FirewallSyncDialog'

type PowerAction = 'stop' | 'reboot'

function adoptable(m: ProviderMachine): boolean {
  return !m.node && !m.ambiguous && m.state === 'running' && !!m.ipv4
}

export function ProviderMachinesTab({
  accountId,
}: Readonly<{ accountId: string }>) {
  const { t } = useTranslation('cloudAccounts')
  const actions = useCloudAccountActions(accountId)
  const list = useProviderMachines(accountId, actions.view)
  const refresh = useRefreshProviderMachines(accountId)
  const power = useProviderMachinePower(accountId)
  const [picked, setPicked] = useState<string[]>([])
  const [adopting, setAdopting] = useState<ProviderMachine[] | null>(null)
  const [firewall, setFirewall] = useState<ProviderMachine | null>(null)
  const [pending, setPending] = useState<{
    machine: ProviderMachine
    action: PowerAction
  } | null>(null)

  const machines = list.data?.machines ?? []
  const selected = machines.filter((m) => picked.includes(m.id))

  function toggle(id: string, on: boolean) {
    setPicked((p) => (on ? [...p, id] : p.filter((x) => x !== id)))
  }

  if (list.isPending) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('machines.loading')}
      </p>
    )
  }
  if (list.isError) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {list.error.message}
      </p>
    )
  }

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-xs text-muted-foreground">
          {t('machines.fetched', {
            when: formatRelativeTime(list.data.fetched_at),
          })}
        </span>
        <div className="ml-auto flex items-center gap-2">
          {actions.build && selected.length > 0 ? (
            <Button
              size="sm"
              onClick={() => {
                setAdopting(selected)
              }}
            >
              {t('machines.adoptSelected', { count: selected.length })}
            </Button>
          ) : null}
          <Button
            size="sm"
            variant="outline"
            disabled={refresh.isPending}
            onClick={() => {
              refresh.mutate()
            }}
          >
            {t('machines.refresh')}
          </Button>
        </div>
      </div>
      {refresh.isError ? (
        <p role="alert" className="text-xs text-destructive">
          {refresh.error.message}
        </p>
      ) : null}
      {machines.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('machines.empty')}</p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-8">
                <span className="sr-only">{t('machines.select')}</span>
              </TableHead>
              <TableHead>{t('machines.name')}</TableHead>
              <TableHead>{t('machines.state')}</TableHead>
              <TableHead>{t('machines.region')}</TableHead>
              <TableHead>{t('machines.size')}</TableHead>
              <TableHead>{t('machines.ips')}</TableHead>
              <TableHead>{t('machines.os')}</TableHead>
              <TableHead>{t('machines.node')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {machines.map((m) => (
              <TableRow key={m.id}>
                <TableCell>
                  {adoptable(m) && actions.build ? (
                    <Checkbox
                      aria-label={t('machines.selectOne', { name: m.name })}
                      checked={picked.includes(m.id)}
                      onCheckedChange={(on) => {
                        toggle(m.id, on)
                      }}
                    />
                  ) : null}
                </TableCell>
                <TableCell className="font-medium">{m.name}</TableCell>
                <TableCell>
                  <StatusBadge
                    tone={instanceTone(m.state)}
                    label={t(`instances.state.${m.state}`, {
                      defaultValue: m.state,
                    })}
                  />
                </TableCell>
                <TableCell className="font-mono text-xs">{m.region}</TableCell>
                <TableCell className="text-xs">{m.size}</TableCell>
                <TableCell className="font-mono text-xs">
                  {[m.ipv4, m.ipv6].filter(Boolean).join(' ') || '-'}
                </TableCell>
                <TableCell className="text-xs">{m.os ?? '-'}</TableCell>
                <TableCell>
                  <div className="flex flex-wrap items-center gap-1">
                    {m.node ? (
                      <Link
                        to="/nodes/$id"
                        params={{ id: m.node.id }}
                        className="text-sm underline"
                      >
                        {m.node.name}
                      </Link>
                    ) : m.ambiguous ? (
                      <Badge variant="warning">{t('machines.ambiguous')}</Badge>
                    ) : adoptable(m) && actions.build ? (
                      <Button
                        size="xs"
                        variant="outline"
                        onClick={() => {
                          setAdopting([m])
                        }}
                      >
                        {t('machines.addAsNode')}
                      </Button>
                    ) : null}
                    {m.node && actions.build ? (
                      <Button
                        size="xs"
                        variant="ghost"
                        onClick={() => {
                          setFirewall(m)
                        }}
                      >
                        {t('machines.firewall')}
                      </Button>
                    ) : null}
                    {actions.operate && m.state === 'running' ? (
                      <>
                        <Button
                          size="xs"
                          variant="ghost"
                          onClick={() => {
                            setPending({ machine: m, action: 'reboot' })
                          }}
                        >
                          {t('machines.restart')}
                        </Button>
                        <Button
                          size="xs"
                          variant="ghost"
                          onClick={() => {
                            setPending({ machine: m, action: 'stop' })
                          }}
                        >
                          {t('machines.stop')}
                        </Button>
                      </>
                    ) : null}
                  </div>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      {adopting ? (
        <AdoptMachineDialog
          accountId={accountId}
          machines={adopting}
          open
          onOpenChange={(open) => {
            if (!open) {
              setAdopting(null)
              setPicked([])
            }
          }}
        />
      ) : null}
      {firewall ? (
        <FirewallSyncDialog
          accountId={accountId}
          machine={firewall}
          open
          onOpenChange={(open) => {
            if (!open) setFirewall(null)
          }}
        />
      ) : null}
      <ConfirmDialog
        open={pending !== null}
        onOpenChange={(open) => {
          if (!open) {
            setPending(null)
            power.reset()
          }
        }}
        title={t(`machines.power.${pending?.action ?? 'stop'}Title`, {
          name: pending?.machine.name,
        })}
        description={
          pending?.machine.node
            ? t('machines.power.nodeBody', { node: pending.machine.node.name })
            : t('machines.power.body')
        }
        confirmLabel={t(
          `machines.${pending?.action === 'reboot' ? 'restart' : 'stop'}`,
        )}
        tone="destructive"
        requireTyped={pending?.machine.node?.name}
        pending={power.isPending}
        error={power.isError ? power.error.message : null}
        onConfirm={() => {
          if (!pending) return
          power.mutate(
            {
              mid: pending.machine.id,
              action: pending.action,
              confirm: pending.machine.node?.name,
            },
            {
              onSuccess: () => {
                setPending(null)
              },
            },
          )
        }}
      />
    </div>
  )
}

// ref: fbbeddd37e5c
