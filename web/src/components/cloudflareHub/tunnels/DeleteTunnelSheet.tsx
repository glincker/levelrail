import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { toast } from '@/components/ui/toast'
import { hubStepUpMessage, useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  hasConnectors,
  isTunnelNotManaged,
  previewDeleteTunnel,
  tunnelsKey,
  useDeleteTunnel,
  type Tunnel,
} from '../../../queries/cloudflareTunnels'

export function DeleteTunnelSheet({
  tunnel,
  onClose,
}: Readonly<{ tunnel: Tunnel; onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const del = useDeleteTunnel()
  const [force, setForce] = useState(false)
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(hubStepUpMessage(e, t)),
  )
  // The dry run runs the ownership and connector checks first, then lists the CNAMEs.
  const preview = useQuery({
    queryKey: [...tunnelsKey, tunnel.id, 'delete-preview', force],
    queryFn: () => previewDeleteTunnel(tunnel.id, force),
    retry: false,
    gcTime: 0,
  })
  const blocked = hasConnectors(preview.error)
  const notManaged = isTunnelNotManaged(preview.error)
  const cnames = preview.data?.cnames ?? []
  const apply = () => {
    setError('')
    void stepUp.run(async () => {
      await del.mutateAsync({ id: tunnel.id, force })
      toast.add({ type: 'success', title: t('tunnels.deleted') })
      onClose()
    }, preview.data?.step_up?.reason)
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-md">
        <SheetHeader>
          <SheetTitle>{t('tunnels.deleteTitle')}</SheetTitle>
          <SheetDescription>
            {t('tunnels.deleteBody', { name: tunnel.name })}
          </SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4" aria-live="polite">
          {preview.isPending ? (
            <p className="text-xs text-muted-foreground">
              {t('dnsEd.checking')}
            </p>
          ) : null}
          {blocked ? (
            <div role="alert" className="grid gap-2 text-sm">
              <p>{preview.error?.message}</p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="w-fit"
                onClick={() => setForce(true)}
              >
                {t('tunnels.deleteForce')}
              </Button>
            </div>
          ) : null}
          {notManaged ? (
            <p role="alert" className="text-sm">
              {preview.error?.message}
            </p>
          ) : null}
          {preview.isError && !blocked && !notManaged ? (
            <LoadError
              error={preview.error}
              onRetry={() => void preview.refetch()}
            />
          ) : null}
          {preview.data ? (
            <section className="grid gap-1">
              <h3 className="text-xs font-medium">
                {t('tunnels.cnamesRemoved', { count: cnames.length })}
              </h3>
              <ul className="grid gap-0.5 font-mono text-xs">
                {cnames.map((c) => (
                  <li key={c} className="rounded-md bg-muted/60 px-2 py-1">
                    {c}
                  </li>
                ))}
              </ul>
            </section>
          ) : null}
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
        </div>
        <SheetFooter className="flex-row justify-end">
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={!preview.data || del.isPending}
            onClick={apply}
          >
            {t('tunnels.deleteConfirm')}
          </Button>
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: cff7b83a9628
