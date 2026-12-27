import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalShell } from '@/components/ui/modal-shell'
import { useSetConnectionDates } from '../../queries/connections'
import type { Connection } from '../../types/connections'

const day = (iso?: string) => iso?.slice(0, 10) ?? ''
// An empty string clears the stored date on the server.
const stamp = (value: string) => (value ? `${value}T00:00:00Z` : '')

export function ConnectionDatesDialog({
  conn,
  onClose,
}: Readonly<{ conn: Connection; onClose: () => void }>) {
  const { t } = useTranslation('integrations')
  const save = useSetConnectionDates()
  const [expires, setExpires] = useState(day(conn.expires_at))
  const [rotate, setRotate] = useState(day(conn.rotate_after))
  const fields = [
    {
      id: 'expires',
      label: t('dates.expires'),
      value: expires,
      set: setExpires,
    },
    { id: 'rotate', label: t('dates.rotate'), value: rotate, set: setRotate },
  ]
  const submit = () =>
    save.mutate(
      {
        ref: conn.ref,
        scope_type: conn.scope_type,
        scope_id: conn.scope_id ?? '',
        // Untouched dates are left out so their time of day survives.
        ...(expires !== day(conn.expires_at) && {
          expires_at: stamp(expires),
        }),
        ...(rotate !== day(conn.rotate_after) && {
          rotate_after: stamp(rotate),
        }),
      },
      { onSuccess: onClose },
    )
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending) onClose()
      }}
      size="sm"
      title={t('dates.title', { name: conn.label })}
      subtitle={t('dates.description')}
      footer={
        <>
          <Button variant="outline" onClick={onClose} disabled={save.isPending}>
            {t('dates.cancel')}
          </Button>
          <Button writeAction onClick={submit} disabled={save.isPending}>
            {t('dates.save')}
          </Button>
        </>
      }
    >
      <div className="space-y-3 text-sm">
        {fields.map((f) => (
          <div key={f.id} className="space-y-1">
            <label htmlFor={`conn-${f.id}`} className="font-medium">
              {f.label}
            </label>
            <div className="flex gap-2">
              <Input
                id={`conn-${f.id}`}
                type="date"
                value={f.value}
                onChange={(e) => f.set(e.target.value)}
              />
              <Button
                variant="outline"
                size="sm"
                disabled={!f.value}
                onClick={() => f.set('')}
                aria-label={t('dates.clearNamed', { field: f.label })}
              >
                {t('dates.clear')}
              </Button>
            </div>
          </div>
        ))}
        {save.error ? (
          <p role="alert" className="text-destructive">
            {save.error.message}
          </p>
        ) : null}
      </div>
    </ModalShell>
  )
}

// ref: 9ad17acdbe0e
