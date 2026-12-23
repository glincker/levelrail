import { useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { useEditAppDomains } from '../../queries/appEnvironmentDomains'
import { ENV_VAR_RE, HOSTNAME_RE } from '../../lib/canvasFlows'
import type { Point } from '../../lib/infraCanvasLayout'

const W = 320
const MASK = '•'.repeat(10)

// Small window at the drop point, clamped inside the viewport.
function Shell({
  at,
  title,
  onClose,
  children,
}: {
  at: Point
  title: string
  onClose: () => void
  children: ReactNode
}) {
  const { t } = useTranslation('infraCanvas')
  const id = useId()
  const ref = useRef<HTMLDivElement>(null)
  // The drop point only exists at runtime, so it is written through the ref.
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    el.style.left = `${Math.max(12, Math.min(at.x + 12, window.innerWidth - W - 12))}px`
    el.style.top = `${Math.max(12, Math.min(at.y + 12, window.innerHeight - 240))}px`
  }, [at.x, at.y])
  return (
    <div
      ref={ref}
      role="dialog"
      aria-modal="false"
      aria-labelledby={id}
      onPointerDown={(e) => e.stopPropagation()}
      onKeyDown={(e) => {
        if (e.key === 'Escape') {
          e.preventDefault()
          e.stopPropagation()
          onClose()
        }
      }}
      className="fixed z-50 w-80 space-y-3 rounded-2xl border border-border bg-card p-3 text-sm text-card-foreground shadow-xl ring-1 ring-foreground/5 motion-safe:animate-in motion-safe:fade-in-0 motion-safe:zoom-in-95"
    >
      <div className="flex items-center gap-2">
        <h2 id={id} className="min-w-0 flex-1 truncate font-medium">
          {title}
        </h2>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('flows.cancel')}
          onClick={onClose}
        >
          <XGlassIcon className="size-4" aria-hidden="true" />
        </Button>
      </div>
      {children}
    </div>
  )
}

export interface PendingConnect {
  app: string
  target: string
  kind: 'database' | 'app'
  envVar: string
  at: Point
}

// Drag from an app's plus handle: names the variables it adds, values stay masked.
export function CanvasConnectConfirm({
  pending,
  canApply,
  onApply,
  onClose,
}: {
  pending: PendingConnect
  canApply: boolean
  onApply: (envVar: string) => void
  onClose: () => void
}) {
  const { t } = useTranslation('infraCanvas')
  const [envVar, setEnvVar] = useState(pending.envVar)
  const valid = ENV_VAR_RE.test(envVar.trim())
  const inputId = useId()
  return (
    <Shell
      at={pending.at}
      title={t('flows.connectTitle', {
        app: pending.app,
        target: pending.target,
      })}
      onClose={onClose}
    >
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (valid) onApply(envVar.trim())
        }}
      >
        <div className="space-y-1">
          <label htmlFor={inputId} className="text-xs text-muted-foreground">
            {t('flows.envAdded', { app: pending.app })}
          </label>
          <div className="flex items-center gap-2 rounded-lg border border-border bg-muted/40 px-2 py-1 font-mono text-xs">
            <Input
              id={inputId}
              autoFocus
              value={envVar}
              onChange={(e) => setEnvVar(e.target.value.toUpperCase())}
              aria-invalid={!valid}
              className="h-7 min-w-0 flex-1 border-0 bg-transparent px-0 font-mono text-xs shadow-none focus-visible:ring-0"
            />
            <span aria-hidden="true">=</span>
            <span
              className="text-muted-foreground"
              aria-label={t('flows.masked')}
            >
              {MASK}
            </span>
          </div>
          {!valid ? (
            <p role="alert" className="text-xs text-destructive">
              {t('flows.envInvalid')}
            </p>
          ) : null}
        </div>
        <p className="text-xs text-muted-foreground">
          {canApply ? t('flows.connectReview') : t('flows.connectDraft')}
        </p>
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" size="sm" onClick={onClose}>
            {t('flows.cancel')}
          </Button>
          <Button type="submit" size="sm" disabled={!valid}>
            {canApply ? t('flows.apply') : t('flows.addToDraft')}
          </Button>
        </div>
      </form>
    </Shell>
  )
}

export interface PendingDomain {
  app: string
  host: string
  // Set when an existing domain node was dropped: it moves off this app.
  fromApp?: string
  at: Point
}

// Route a host to an app through the app domains endpoint; a move removes it from the old app first.
export function CanvasDomainConfirm({
  pending,
  canQueue = false,
  onQueue,
  onClose,
}: {
  pending: PendingDomain
  // With IaC on the route joins the draft and the review shows the plan.
  canQueue?: boolean
  onQueue?: (host: string) => void
  onClose: () => void
}) {
  const { t } = useTranslation('infraCanvas')
  const [host, setHost] = useState(pending.host)
  const target = useEditAppDomains(pending.app)
  const source = useEditAppDomains(pending.fromApp ?? pending.app)
  const value = host.trim().toLowerCase()
  const valid = HOSTNAME_RE.test(value)
  const busy = target.isPending || source.isPending
  const inputId = useId()

  const fail = (err: Error) =>
    toast.add({
      title: t('flows.domainFailed'),
      description: err.message,
      type: 'error',
    })
  const add = () =>
    target.mutate(
      { add: [value] },
      {
        onSuccess: () => {
          toast.add({
            title: t('flows.domainAdded', { host: value, app: pending.app }),
            type: 'success',
          })
          onClose()
        },
        onError: (err) => {
          fail(err)
          // Puts a moved host back where it was.
          if (pending.fromApp) source.mutate({ add: [value] })
        },
      },
    )

  return (
    <Shell
      at={pending.at}
      title={
        pending.fromApp
          ? t('flows.moveDomainTitle', { app: pending.app })
          : t('flows.domainTitle', { app: pending.app })
      }
      onClose={onClose}
    >
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (!valid || busy) return
          if (canQueue && onQueue) {
            onQueue(value)
            return
          }
          if (pending.fromApp) {
            source.mutate(
              { remove: [value] },
              { onSuccess: add, onError: fail },
            )
          } else add()
        }}
      >
        <div className="space-y-1">
          <label htmlFor={inputId} className="text-xs text-muted-foreground">
            {t('flows.host')}
          </label>
          <Input
            id={inputId}
            autoFocus={!pending.fromApp}
            readOnly={pending.fromApp !== undefined}
            value={host}
            onChange={(e) => setHost(e.target.value)}
            aria-invalid={!valid}
            className="h-8 font-mono text-xs"
          />
          {!valid ? (
            <p role="alert" className="text-xs text-destructive">
              {t('flows.hostInvalid')}
            </p>
          ) : null}
        </div>
        {pending.fromApp ? (
          <p className="text-xs text-muted-foreground">
            {t('flows.moveHint', { from: pending.fromApp, to: pending.app })}
          </p>
        ) : null}
        {canQueue ? (
          <p className="text-xs text-muted-foreground">
            {t('flows.connectReview')}
          </p>
        ) : null}
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" size="sm" onClick={onClose}>
            {t('flows.cancel')}
          </Button>
          <Button
            type="submit"
            size="sm"
            disabled={!valid || busy}
            autoFocus={pending.fromApp !== undefined}
          >
            {canQueue ? t('flows.apply') : t('flows.route')}
          </Button>
        </div>
      </form>
    </Shell>
  )
}

// ref: 4c8e9812b7a2
