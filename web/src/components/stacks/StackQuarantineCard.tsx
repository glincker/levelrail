import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { formatAbsolute } from '../../lib/dateFormat'
import {
  useResolveStackQuarantine,
  useStackQuarantine,
  type StackQuarantineRow,
} from '../../queries/stackQuarantine'

// Hidden unless rows exist: stacks without cloud state answer with an empty list or an error.
export function StackQuarantineCard({ name }: Readonly<{ name: string }>) {
  const { t: ta } = useTranslation('stackQuarantine')
  const rows = useStackQuarantine(name)
  const resolve = useResolveStackQuarantine(name)
  const [target, setTarget] = useState<StackQuarantineRow | null>(null)
  const [typed, setTyped] = useState('')

  if (!rows.data?.length) return null

  function close() {
    setTarget(null)
    setTyped('')
  }

  return (
    <section
      className="space-y-3 rounded-xl border border-border bg-card p-3 shadow-sm"
      aria-label={ta('title')}
    >
      <h3 className="text-sm font-semibold">{ta('title')}</h3>
      <p className="text-xs text-muted-foreground">{ta('intro')}</p>
      <ul className="space-y-2">
        {rows.data.map((r) => (
          <li key={r.id} className="flex items-center justify-between gap-3">
            <div className="min-w-0 text-sm">
              <div className="font-medium break-all">{r.account}</div>
              <div className="text-xs break-words text-muted-foreground">
                {r.reason}
                {' / '}
                {ta('since', { when: formatAbsolute(r.created_at) })}
              </div>
            </div>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                setTarget(r)
              }}
            >
              {ta('release')}
            </Button>
          </li>
        ))}
      </ul>
      <ModalShell
        open={target !== null}
        onOpenChange={(open) => {
          if (!open) close()
        }}
        size="sm"
        title={ta('confirmTitle', { account: target?.account ?? '' })}
        subtitle={ta('confirmBody', { name })}
      >
        <form
          onSubmit={(e) => {
            e.preventDefault()
            if (!target || typed !== name) return
            resolve.mutate(target.id, {
              onSuccess: () => {
                toast.add({ title: ta('released'), type: 'success' })
                close()
              },
              onError: (err) => {
                toast.add({
                  title: ta('failed'),
                  description: err.message,
                  type: 'error',
                })
              },
            })
          }}
        >
          <Input
            aria-label={ta('confirmLabel')}
            value={typed}
            autoComplete="off"
            onChange={(e) => {
              setTyped(e.target.value)
            }}
          />
          <ModalFooter>
            <Button type="button" variant="ghost" onClick={close}>
              {ta('cancel')}
            </Button>
            <Button
              type="submit"
              variant="destructive"
              disabled={typed !== name || resolve.isPending}
            >
              {ta('release')}
            </Button>
          </ModalFooter>
        </form>
      </ModalShell>
    </section>
  )
}

// ref: 98c9b17ab986
