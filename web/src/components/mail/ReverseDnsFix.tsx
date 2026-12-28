import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { useAbilities } from '../../hooks/useAbilities'
import {
  useReverseDns,
  useSetReverseDns,
  type ReverseDnsRow,
} from '../../queries/reverseDns'

/** Checks the reverse DNS of the server addresses and sets it where a connected cloud can. */
export function ReverseDnsFix() {
  const { t } = useTranslation('reverseDns')
  const { can } = useAbilities()
  const [draft, setDraft] = useState('')
  const [name, setName] = useState('')
  const [target, setTarget] = useState<ReverseDnsRow | null>(null)
  const result = useReverseDns(name)
  const set = useSetReverseDns()
  if (!can('root')) return null
  const rows = result.data?.addresses

  return (
    <section
      aria-label={t('title')}
      className="glinr-surface space-y-2 p-(--glinr-card-pad)"
    >
      <h2 className="text-sm font-semibold">{t('title')}</h2>
      <p className="text-xs text-muted-foreground">{t('description')}</p>
      <form
        className="flex flex-wrap items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          setName(draft.trim())
        }}
      >
        <label className="space-y-1 text-xs">
          <span>{t('host')}</span>
          <Input
            className="w-64 font-mono"
            required
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
          />
        </label>
        <Button type="submit" size="sm" variant="outline">
          {t('check')}
        </Button>
      </form>
      {result.error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {result.error.message}
        </p>
      ) : null}
      {rows?.length === 0 ? <p className="text-xs">{t('noAddress')}</p> : null}
      <ul className="divide-y divide-border">
        {rows?.map((row) => (
          <li key={row.ip} className="flex flex-wrap items-center gap-2 py-2">
            <span className="font-mono text-sm">{row.ip}</span>
            <span className="text-xs break-all text-muted-foreground">
              {t('current', { name: row.current ?? t('none') })}
            </span>
            {row.matches ? (
              <span className="ml-auto text-xs text-tone-success">
                {t('matches')}
              </span>
            ) : !row.forward_ok ? (
              <span className="ml-auto text-xs">
                {t('forwardMissing', { ip: row.ip })}
              </span>
            ) : row.provider ? (
              <Button
                type="button"
                size="sm"
                writeAction
                className="ml-auto"
                onClick={() => setTarget(row)}
              >
                {t('set')}
              </Button>
            ) : (
              <span className="ml-auto text-xs">{t('manual')}</span>
            )}
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={target !== null}
        onOpenChange={(open) => {
          if (!open) setTarget(null)
        }}
        title={t('confirmTitle')}
        description={t('confirm', {
          ip: target?.ip ?? '',
          name,
          server: target?.server_name ?? '',
        })}
        confirmLabel={t('set')}
        pending={set.isPending}
        error={set.error?.message ?? null}
        onConfirm={() => {
          if (!target) return
          set.mutate(
            { ip: target.ip, name },
            { onSuccess: () => setTarget(null) },
          )
        }}
      />
    </section>
  )
}

// ref: df7b353b2f30
