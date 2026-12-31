import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  domainMoveListQueryOptions,
  usePlanDomainMove,
  useStartDomainMove,
} from '../../queries/domainMoves'
import { DomainMovePlan } from './DomainMovePlan'
import { DomainMoveProgress } from './DomainMoveProgress'

const EARLIER_SHOWN = 5

export default function DomainMoveDialog({
  from: initialFrom,
  to: initialTo,
  onClose,
}: {
  from: string
  to: string
  onClose: () => void
}) {
  const { t } = useTranslation('domainMoveAll')
  const [from, setFrom] = useState(initialFrom)
  const [to, setTo] = useState(initialTo)
  const [proxied, setProxied] = useState(false)
  const [moveId, setMoveId] = useState<string | null>(null)
  const plan = usePlanDomainMove()
  const start = useStartDomainMove()
  const earlier = useQuery(domainMoveListQueryOptions())
  const moves = (earlier.data?.moves ?? []).slice(0, EARLIER_SHOWN)
  const shown = plan.data
  const movable = (shown?.hosts ?? []).filter(
    (h) => (h.blockers ?? []).length === 0,
  ).length
  const error = start.error ?? plan.error

  function review() {
    start.reset()
    plan.mutate({ from: from.trim(), to: to.trim() })
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="xl"
      title={t('title')}
      subtitle={t('subtitle')}
      keepOpenOnOutsidePress
    >
      {earlier.isError && !earlier.data ? (
        <LoadError
          error={earlier.error}
          onRetry={() => void earlier.refetch()}
        />
      ) : null}
      {moveId ? (
        <DomainMoveProgress id={moveId} onClose={onClose} />
      ) : (
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault()
            review()
          }}
        >
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="move-from">{t('from')}</Label>
              <Input
                id="move-from"
                className="font-mono"
                placeholder={t('fromPlaceholder')}
                value={from}
                onChange={(e) => {
                  setFrom(e.target.value)
                  plan.reset()
                }}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="move-to">{t('to')}</Label>
              <Input
                id="move-to"
                className="font-mono"
                placeholder={t('toPlaceholder')}
                value={to}
                onChange={(e) => {
                  setTo(e.target.value)
                  plan.reset()
                }}
              />
            </div>
          </div>
          {!shown && moves.length > 0 ? (
            <div className="space-y-1">
              <p className="text-xs font-medium">{t('earlier')}</p>
              {moves.map((m) => (
                <Button
                  key={m.id}
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="flex w-full justify-between font-mono text-xs"
                  onClick={() => {
                    setMoveId(m.id)
                  }}
                >
                  <span>
                    {m.from} {'->'} {m.to}
                  </span>
                  <span className="text-muted-foreground">
                    {t(`status.${m.status}`)}
                  </span>
                </Button>
              ))}
            </div>
          ) : null}
          {shown ? <DomainMovePlan plan={shown} /> : null}
          {error ? (
            <p className="text-sm text-destructive" role="alert">
              {error.message}
            </p>
          ) : null}
          <ModalFooter
            status={
              shown ? (
                <span className="flex items-center gap-2">
                  <Checkbox
                    id="move-proxied"
                    checked={proxied}
                    onCheckedChange={(v) => {
                      setProxied(v === true)
                    }}
                  />
                  <Label htmlFor="move-proxied" className="text-xs">
                    {t('allowProxied')}
                  </Label>
                </span>
              ) : null
            }
          >
            <Button type="button" variant="ghost" onClick={onClose}>
              {t('cancel')}
            </Button>
            <Button
              type="submit"
              variant={shown ? 'outline' : 'default'}
              disabled={!from.trim() || !to.trim() || plan.isPending}
            >
              {t('review')}
            </Button>
            {shown ? (
              <Button
                type="button"
                disabled={movable === 0 || start.isPending}
                onClick={() => {
                  start.mutate(
                    {
                      from: shown.from,
                      to: shown.to,
                      plan_hash: shown.plan_hash,
                      allow_proxied: proxied,
                    },
                    {
                      onSuccess: (m) => {
                        setMoveId(m.id)
                      },
                    },
                  )
                }}
              >
                {t('move', { count: movable })}
              </Button>
            ) : null}
          </ModalFooter>
        </form>
      )}
    </ModalShell>
  )
}

// ref: 941d3de6f65f
