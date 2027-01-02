import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { useCopyToClipboard } from '@/hooks/useCopyToClipboard'
import { formatDateTime } from '@/lib/formatDate'
import { shellQuote } from '../../lib/shellQuote'
import {
  debugCopiesQueryOptions,
  useRemoveDebugCopy,
  useStartDebugCopy,
  type DebugCopy,
} from '../../queries/debugCopy'
import { LazyAppTerminal } from '../LazyAppTerminal'

export function DebugCopySheet({
  appName,
  deployId,
  onClose,
}: {
  appName: string
  deployId?: string
  onClose: () => void
}) {
  const { t } = useTranslation('debugCopy')
  const [active, setActive] = useState<DebugCopy | null>(null)
  const [doomed, setDoomed] = useState<string | null>(null)
  const copies = useQuery(debugCopiesQueryOptions(appName))
  const start = useStartDebugCopy(appName)
  const remove = useRemoveDebugCopy(appName)
  const running = (copies.data ?? []).filter((c) => c.running)
  const error = start.error ?? remove.error

  return (
    <Sheet
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <SheetContent className="overflow-y-auto sm:max-w-3xl">
        <SheetHeader>
          <SheetTitle>{t('title', { name: appName })}</SheetTitle>
          <SheetDescription>{t('description')}</SheetDescription>
        </SheetHeader>
        <SheetBody className="space-y-4">
          {error ? (
            <p role="alert" className="text-sm text-tone-danger">
              {error.message}
            </p>
          ) : null}
          {active ? (
            <ActiveCopy
              copy={active}
              removing={remove.isPending}
              onRemove={() => {
                setDoomed(active.id)
              }}
            />
          ) : (
            <>
              <ul className="list-disc space-y-1 pl-5 text-sm text-muted-foreground">
                <li>{t('factSame')}</li>
                <li>{t('factIsolated')}</li>
                <li>{t('factLimit')}</li>
              </ul>
              <Button
                type="button"
                disabled={start.isPending}
                onClick={() => {
                  remove.reset()
                  start.mutate({ deployId }, { onSuccess: setActive })
                }}
              >
                {start.isPending ? t('starting') : t('start')}
              </Button>
              {copies.isError ? (
                <LoadError
                  error={copies.error}
                  onRetry={() => void copies.refetch()}
                />
              ) : null}
              {running.length > 0 ? (
                <section aria-label={t('existing')} className="space-y-2">
                  <h3 className="text-sm font-medium text-foreground">
                    {t('existing')}
                  </h3>
                  <ul className="divide-y rounded-lg border">
                    {running.map((c) => (
                      <li
                        key={c.id}
                        className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
                      >
                        <div className="min-w-0 text-sm">
                          <p className="font-mono text-xs break-all">
                            {c.image}
                          </p>
                          <p className="text-xs text-muted-foreground">
                            {t('expires', {
                              time: formatDateTime(new Date(c.expires_at)),
                            })}
                          </p>
                        </div>
                        <div className="flex gap-2">
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            onClick={() => {
                              setActive(c)
                            }}
                          >
                            {t('open')}
                          </Button>
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            disabled={remove.isPending}
                            onClick={() => {
                              setDoomed(c.id)
                            }}
                          >
                            {t('remove')}
                          </Button>
                        </div>
                      </li>
                    ))}
                  </ul>
                </section>
              ) : null}
            </>
          )}
        </SheetBody>
        <ConfirmDialog
          open={doomed !== null}
          onOpenChange={(open) => {
            if (!open) setDoomed(null)
          }}
          title={t('confirmRemove.title')}
          description={t('confirmRemove.description')}
          confirmLabel={t('remove')}
          pendingLabel={t('removing')}
          tone="destructive"
          pending={remove.isPending}
          error={remove.error?.message}
          onConfirm={() => {
            if (doomed === null) return
            remove.mutate(doomed, {
              onSuccess: () => {
                if (active?.id === doomed) setActive(null)
                setDoomed(null)
              },
            })
          }}
        />
      </SheetContent>
    </Sheet>
  )
}

function ActiveCopy({
  copy,
  removing,
  onRemove,
}: {
  copy: DebugCopy
  removing: boolean
  onRemove: () => void
}) {
  const { t } = useTranslation('debugCopy')
  const { copied, copy: copyToClipboard } = useCopyToClipboard()
  const command = shellQuote(copy.original_command)
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted-foreground">
          {t('expires', { time: formatDateTime(new Date(copy.expires_at)) })}
        </p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={removing}
          onClick={onRemove}
        >
          {removing ? t('removing') : t('remove')}
        </Button>
      </div>
      {command ? (
        <div className="space-y-1">
          <p className="text-sm font-medium text-foreground">{t('command')}</p>
          <div className="flex items-start gap-2 rounded-lg border bg-glinr-code-bg p-2">
            <code className="min-w-0 flex-1 font-mono text-xs break-all text-glinr-code-fg">
              {command}
            </code>
            <Button
              type="button"
              size="xs"
              variant="outline"
              onClick={() => {
                copyToClipboard(command)
              }}
            >
              {copied ? t('copied') : t('copy')}
            </Button>
          </div>
        </div>
      ) : null}
      <LazyAppTerminal
        name={copy.app}
        debugCopyId={copy.id}
        description={t('terminal')}
      />
    </>
  )
}
