import { useState } from 'react'
import { RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { usePreviewReplay } from '../queries/previewReplay'

// PreviewReplayDialog compares captured reads on the live app and on a preview.
export function PreviewReplayDialog({
  appName,
  prNumber,
}: {
  appName: string
  prNumber: number
}) {
  const t = useUntypedNamespaceT('previews')
  const [open, setOpen] = useState(false)
  const replay = usePreviewReplay(appName)

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        <RefreshCwGlassIcon size="1.4em" />
        {t('replayLive.button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="lg"
        title={t('replayLive.title', { number: prNumber })}
        subtitle={t('replayLive.description')}
        footer={
          <Button
            type="button"
            disabled={replay.isPending}
            onClick={() => {
              replay.mutate(prNumber)
            }}
          >
            {t('replayLive.run')}
          </Button>
        }
      >
        {replay.isError ? (
          <p className="text-sm text-destructive" role="alert">
            {replay.error.message}
          </p>
        ) : null}
        {replay.data ? (
          <div className="space-y-2">
            <div role="status">
              <p
                className={
                  replay.data.verdict === 'different'
                    ? 'text-sm font-medium text-destructive'
                    : 'text-sm font-medium'
                }
              >
                {t(`replayLive.verdict.${replay.data.verdict}`)}
              </p>
              <p className="text-sm">
                {t('replayLive.summary', {
                  replayed: replay.data.counts.replayed,
                  differs: replay.data.counts.differs,
                  eligible: replay.data.counts.eligible,
                })}
              </p>
              <p className="text-xs text-muted-foreground">
                {t('replayLive.coverage', {
                  captured: replay.data.counts.captured,
                  compared: replay.data.counts.compared,
                  refused: replay.data.counts.refused,
                  slower: replay.data.counts.slower,
                })}
              </p>
            </div>
            <ul className="divide-y text-sm">
              {replay.data.items.map((item, i) => (
                <li key={i} className="space-y-0.5 py-2">
                  <p className="break-all font-mono text-foreground">
                    {item.method} {item.path}
                  </p>
                  <p
                    className={
                      item.differs
                        ? 'text-destructive'
                        : 'text-muted-foreground'
                    }
                  >
                    {t('replayLive.row', {
                      live: item.live.error ?? item.live.status,
                      preview: item.preview.error ?? item.preview.status,
                      liveMs: Math.round(item.live.duration_ms),
                      previewMs: Math.round(item.preview.duration_ms),
                    })}
                  </p>
                  {item.reasons?.map((reason) => (
                    <p key={reason} className="text-xs text-destructive">
                      {t(`replayLive.reason.${reason}`)}
                    </p>
                  ))}
                  {!item.compared ? (
                    <p className="text-xs text-muted-foreground">
                      {t('replayLive.notCompared')}
                    </p>
                  ) : null}
                  {[
                    ...(item.shape_added ?? []).map((k) => `+ ${k}`),
                    ...(item.shape_removed ?? []).map((k) => `- ${k}`),
                  ].map((line) => (
                    <p key={line} className="break-all font-mono text-xs">
                      {line}
                    </p>
                  ))}
                </li>
              ))}
            </ul>
          </div>
        ) : null}
      </ModalShell>
    </>
  )
}

// ref: 11485902a2ab
