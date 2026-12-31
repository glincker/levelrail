import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/LoadError'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { RoleGate } from '@/components/ui/RoleGate'
import { Skeleton } from '@/components/ui/skeleton'
import { formatSize } from '@/lib/format'
import {
  useAddDatabaseReadCopy,
  useDatabaseReadCopies,
  useRemoveDatabaseReadCopy,
  type DatabaseCopy,
} from '../../../queries/databaseReadCopies'
import { PromoteCopyDialog } from './PromoteCopyDialog'
import { useNodeListOptional } from '../../../queries/nodes'

export function ReadCopiesCard({
  name,
  primaryNodeId,
}: {
  name: string
  primaryNodeId?: string
}) {
  const { t } = useTranslation('dbOverview')
  const copies = useDatabaseReadCopies(name)
  const nodes = useNodeListOptional()
  const add = useAddDatabaseReadCopy(name)
  const remove = useRemoveDatabaseReadCopy(name)
  const [picked, setPicked] = useState('')
  const [removing, setRemoving] = useState<DatabaseCopy | null>(null)
  const [promoting, setPromoting] = useState<DatabaseCopy | null>(null)
  const selectId = useId()

  if (copies.data === null) return null
  if (copies.isPending) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>{t('copies.title')}</CardTitle>
        </CardHeader>
        <CardContent>
          <Skeleton className="h-10 w-full" />
        </CardContent>
      </Card>
    )
  }

  const rows = copies.data ?? []
  const serverName = (id: string) =>
    nodes.data?.find((n) => n.id === id)?.name ?? id
  const available = (nodes.data ?? []).filter(
    (n) =>
      !rows.some((c) => c.node_id === n.id) &&
      (primaryNodeId ? n.id !== primaryNodeId : !n.is_local),
  )

  const lag = (c: DatabaseCopy) => {
    const parts: string[] = []
    if (c.lag_seconds != null) {
      parts.push(t('copies.seconds', { seconds: c.lag_seconds }))
    }
    if (c.lag_bytes != null) parts.push(formatSize(c.lag_bytes))
    return parts.length ? parts.join(', ') : t('copies.unknownLag')
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('copies.title')}</CardTitle>
        <p className="text-sm text-muted-foreground">
          {t('copies.description')}
        </p>
      </CardHeader>
      <CardContent className="space-y-4">
        {copies.isError ? (
          <LoadError
            error={copies.error}
            onRetry={() => void copies.refetch()}
          />
        ) : rows.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('copies.none')}</p>
        ) : (
          <ul className="divide-y divide-border">
            {rows.map((c) => (
              <li
                key={c.node_id}
                className="flex flex-wrap items-center gap-x-4 gap-y-1 py-2 text-sm"
              >
                <span className="font-medium">{serverName(c.node_id)}</span>
                <span className="text-muted-foreground">{c.zone}</span>
                <span>
                  {t(`copies.state.${c.state}` as 'copies.state.pending', {
                    defaultValue: c.state,
                  })}
                </span>
                {c.role === 'replica' ? (
                  <>
                    <span className="text-muted-foreground">
                      {t('copies.lag', { lag: lag(c) })}
                    </span>
                    <span className="ml-auto flex gap-1">
                      <RoleGate ability="root">
                        <Button
                          type="button"
                          size="xs"
                          variant="outline"
                          disabled={
                            c.state !== 'streaming' && c.state !== 'lagging'
                          }
                          onClick={() => {
                            setPromoting(c)
                          }}
                        >
                          {t('copies.promote')}
                        </Button>
                      </RoleGate>
                      {/* Database admin is enforced by the server only. */}
                      <RoleGate ability="root">
                        <Button
                          type="button"
                          size="xs"
                          variant="ghost"
                          disabled={c.state.startsWith('removing')}
                          onClick={() => {
                            remove.reset()
                            setRemoving(c)
                          }}
                        >
                          {t('copies.remove')}
                        </Button>
                      </RoleGate>
                    </span>
                  </>
                ) : (
                  <span className="text-muted-foreground">
                    {t('copies.primary')}
                  </span>
                )}
                {c.message ? (
                  <span className="w-full text-xs break-words text-muted-foreground">
                    {c.message}
                  </span>
                ) : null}
              </li>
            ))}
          </ul>
        )}

        {nodes.isPending ? (
          <Skeleton className="h-10 w-64" />
        ) : available.length > 0 ? (
          <form
            className="flex flex-wrap items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              if (picked) {
                add.mutate(picked, {
                  onSuccess: () => {
                    setPicked('')
                  },
                })
              }
            }}
          >
            <div className="grid gap-1.5">
              <Label htmlFor={selectId}>{t('copies.server')}</Label>
              <NativeSelect
                id={selectId}
                value={picked}
                onChange={(e) => {
                  setPicked(e.target.value)
                  add.reset()
                }}
              >
                <option value="">{t('copies.choose')}</option>
                {available.map((n) => (
                  <option key={n.id} value={n.id}>
                    {n.name}
                  </option>
                ))}
              </NativeSelect>
            </div>
            <RoleGate ability="root">
              <Button
                type="submit"
                writeAction
                disabled={!picked || add.isPending}
              >
                {add.isPending ? t('copies.adding') : t('copies.add')}
              </Button>
            </RoleGate>
          </form>
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('copies.noServer')}
          </p>
        )}
        {picked ? (
          <p className="text-sm text-muted-foreground" role="status">
            {t('copies.addNote', { name, server: serverName(picked) })}
          </p>
        ) : null}
        {add.isError ? (
          <p className="text-sm text-destructive" role="alert">
            {add.error.message}
          </p>
        ) : null}
        {add.data?.warnings?.map((w) => (
          <p key={w} className="text-sm text-muted-foreground">
            {w}
          </p>
        ))}
      </CardContent>
      {promoting ? (
        <PromoteCopyDialog
          name={name}
          copy={promoting}
          server={serverName(promoting.node_id)}
          onClose={() => {
            setPromoting(null)
          }}
        />
      ) : null}
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) setRemoving(null)
        }}
        tone="destructive"
        title={t('copies.removeTitle', {
          server: removing ? serverName(removing.node_id) : '',
        })}
        description={t('copies.removeBody')}
        confirmLabel={t('copies.remove')}
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          if (removing) {
            remove.mutate(removing.node_id, {
              onSuccess: () => {
                setRemoving(null)
              },
            })
          }
        }}
      />
    </Card>
  )
}

// ref: 08b08f4a12ff
