import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  previewNodePatch,
  usePatchBatch,
  useStartPatchBatch,
  useStopPatchBatch,
  type PatchBatch,
  type PatchPreview,
} from '../../queries/nodePatch'
import type { NodeResource } from '../../types/nodeDetail'
import { patchErrorMessage } from './patchErrors'

const CONFIRM_WORD = 'APPLY'

interface Checked {
  node: NodeResource
  preview?: PatchPreview
  error?: unknown
}

function BatchProgress({ batch }: { batch: PatchBatch }) {
  const { t } = useTranslation(['nodePatch', 'patchBatch'])
  const summary =
    batch.status === 'failed'
      ? t('batch.summary.failed', { error: batch.error ?? '' })
      : batch.status === 'succeeded'
        ? t('batch.summary.succeeded')
        : batch.status === 'interrupted'
          ? t('batch.summary.interrupted')
          : batch.status === 'stopped'
            ? t('batch.summary.stopped')
            : t('batch.summary.running')
  return (
    <div className="space-y-2" aria-live="polite">
      <p className="text-sm">{summary}</p>
      <ol className="divide-y divide-border rounded-md border border-border">
        {batch.servers.map((s) => (
          <li
            key={s.node_id}
            className="space-y-1 px-3 py-2 text-sm wrap-anywhere"
          >
            <div className="flex items-center justify-between gap-2">
              <span>{s.name}</span>
              <Badge variant={s.status === 'failed' ? 'destructive' : 'muted'}>
                {t(`batch.state.${s.status}`)}
              </Badge>
            </div>
            {s.status === 'running' && s.phase ? (
              <p className="text-xs text-muted-foreground">
                {t(`patchBatch:phase.${s.phase}`)}
              </p>
            ) : null}
            {s.already_down?.length ? (
              <p className="text-xs text-tone-warning">
                {t('patchBatch:alreadyDown', {
                  names: s.already_down.join(', '),
                })}
              </p>
            ) : null}
            {s.error ? (
              <p className="text-xs text-tone-danger">{s.error}</p>
            ) : null}
            {s.reboot_required ? (
              <p className="text-xs text-tone-warning">{t('batch.reboot')}</p>
            ) : null}
          </li>
        ))}
      </ol>
    </div>
  )
}

interface Props {
  nodes: NodeResource[]
  onClose: () => void
}

// Pick, preview once, then watch the control plane update the servers one by one.
export default function PatchServersDialog({ nodes, onClose }: Props) {
  const { t } = useTranslation(['nodePatch', 'patchBatch'])
  const batch = usePatchBatch()
  const start = useStartPatchBatch()
  const stop = useStopPatchBatch()
  // Pick order is the update order.
  const [picked, setPicked] = useState<string[]>([])
  const [checked, setChecked] = useState<Checked[] | null>(null)
  const [checking, setChecking] = useState(false)
  const [typed, setTyped] = useState('')
  const [dismissed, setDismissed] = useState<string | null>(null)

  const current = batch.data ?? null
  const live =
    current && (current.status === 'running' || current.id !== dismissed)
      ? current
      : null
  const ready = (checked ?? []).filter((c) => c.preview?.packages.length)
  // The control plane names its own server "local", whatever id the node list uses.
  const remaining =
    live?.status === 'stopped'
      ? nodes.filter((n) =>
          live.servers.some(
            (s) =>
              s.status === 'skipped' &&
              (s.node_id === n.id || (n.is_local && s.node_id === 'local')),
          ),
        )
      : []

  function updateRemaining(batchId: string) {
    const ids = remaining.map((n) => n.id)
    setDismissed(batchId)
    setPicked(ids)
    void preview(ids)
  }

  async function preview(ids: string[]) {
    setChecking(true)
    start.reset()
    const out: Checked[] = []
    for (const id of ids) {
      const node = nodes.find((n) => n.id === id)
      if (!node) continue
      try {
        const res = await previewNodePatch(id, {
          include_all: false,
          refresh: true,
        })
        out.push({ node, preview: res })
      } catch (error) {
        out.push({ node, error })
      }
    }
    out.sort((a, b) => Number(a.node.is_local) - Number(b.node.is_local))
    setChecked(out)
    setChecking(false)
  }

  function submit() {
    start.mutate(
      ready.map((c) => ({
        node_id: c.node.id,
        preview_id: c.preview?.preview_id ?? '',
      })),
      {
        onSuccess: () => {
          setChecked(null)
          setPicked([])
          setTyped('')
        },
      },
    )
  }

  return (
    <ModalShell
      open={true}
      onOpenChange={(open) => (open ? undefined : onClose())}
      size="md"
      title={t('batch.title')}
      subtitle={t('batch.description')}
      focusBody
    >
      <div className="grid gap-4">
        {batch.isError ? (
          <Alert variant="destructive" role="alert">
            <AlertDescription>{t('batch.loadFailed')}</AlertDescription>
          </Alert>
        ) : null}
        {start.isError ? (
          <Alert variant="destructive" role="alert">
            <AlertDescription>
              {t('batch.startFailed')} {start.error.message}
            </AlertDescription>
          </Alert>
        ) : null}

        {stop.isError ? (
          <Alert variant="destructive" role="alert">
            <AlertDescription>
              {t('batch.stopFailed')} {stop.error.message}
            </AlertDescription>
          </Alert>
        ) : null}

        {live ? (
          <BatchProgress batch={live} />
        ) : checking && !checked ? (
          <p className="text-sm" aria-live="polite">
            {t('batch.previewing')}
          </p>
        ) : checked ? (
          <>
            <ol className="divide-y divide-border rounded-md border border-border">
              {checked.map(({ node, preview: p, error }) => (
                <li
                  key={node.id}
                  className="space-y-1 px-3 py-2 text-sm wrap-anywhere"
                >
                  <span className="font-medium">{node.name}</span>
                  <p className="text-xs text-muted-foreground">
                    {error
                      ? t('batch.leftOut', {
                          reason: patchErrorMessage(t, error),
                        })
                      : p?.packages.length
                        ? t('batch.count', {
                            count: p.packages.length,
                            names: p.packages.map((x) => x.name).join(', '),
                          })
                        : t('batch.nothing')}
                  </p>
                </li>
              ))}
            </ol>
            <div className="flex flex-wrap items-center gap-2">
              <label htmlFor="patch-batch-confirm" className="text-xs">
                {t('batch.typeToConfirm')}
              </label>
              <Input
                id="patch-batch-confirm"
                value={typed}
                autoComplete="off"
                onChange={(e) => setTyped(e.target.value)}
                className="h-8 max-w-40"
              />
            </div>
          </>
        ) : (
          <fieldset className="space-y-2">
            <legend className="mb-2 text-xs font-medium">
              {t('batch.pick')}
            </legend>
            {nodes.map((n) => {
              const at = picked.indexOf(n.id)
              return (
                <label key={n.id} className="flex items-center gap-2 text-sm">
                  <Checkbox
                    checked={at >= 0}
                    onCheckedChange={(on) =>
                      setPicked((list) =>
                        on === true
                          ? [...list, n.id]
                          : list.filter((id) => id !== n.id),
                      )
                    }
                  />
                  <span>{n.name}</span>
                  {n.is_local ? (
                    <span className="text-xs text-muted-foreground">
                      {t('batch.mainLast')}
                    </span>
                  ) : at >= 0 ? (
                    <Badge variant="muted">{at + 1}</Badge>
                  ) : null}
                </label>
              )
            })}
          </fieldset>
        )}

        <ModalFooter>
          {live ? (
            <>
              {live.status === 'running' ? (
                <Button
                  type="button"
                  variant="outline"
                  disabled={live.stop_requested || stop.isPending}
                  onClick={() => stop.mutate()}
                >
                  {live.stop_requested ? t('batch.stopping') : t('batch.stop')}
                </Button>
              ) : (
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => setDismissed(live.id)}
                >
                  {t('batch.new')}
                </Button>
              )}
              <Button type="button" variant="outline" onClick={onClose}>
                {t('batch.close')}
              </Button>
              {remaining.length > 0 ? (
                <Button type="button" onClick={() => updateRemaining(live.id)}>
                  {t('patchBatch:updateRemaining', { count: remaining.length })}
                </Button>
              ) : null}
            </>
          ) : checked ? (
            <>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setChecked(null)
                  setTyped('')
                  start.reset()
                }}
              >
                {t('batch.back')}
              </Button>
              <Button
                type="button"
                disabled={
                  ready.length === 0 ||
                  typed.trim() !== CONFIRM_WORD ||
                  start.isPending
                }
                onClick={submit}
              >
                {t('batch.apply', { count: ready.length })}
              </Button>
            </>
          ) : (
            <>
              <Button type="button" variant="outline" onClick={onClose}>
                {t('batch.cancel')}
              </Button>
              <Button
                type="button"
                disabled={picked.length === 0 || checking || batch.isPending}
                onClick={() => void preview(picked)}
              >
                {checking ? t('batch.previewing') : t('batch.preview')}
              </Button>
            </>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: e196b5220057
