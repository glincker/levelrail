import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/LoadError'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatDateTime } from '@/lib/formatDate'
import {
  attentionFeedKeys,
  attentionFeedQueryOptions,
  type AttentionFeedItem,
} from '../../queries/attentionFeed'
import { usePluginDiagnostics } from '../../queries/pluginDiagnostics'
import { useRefreshMarketplace } from '../../queries/pluginMarketplace'
import { useRestartPlugin } from '../../queries/plugins'

const KINDS = [
  'plugin_down',
  'plugin_key_untrusted',
  'plugin_source_failing',
  'plugin_updates',
]

// The hash opens the collapsed section and scrolls to it.
function openSection(id: string) {
  window.location.hash = id
}

function OutputDialog({
  name,
  onClose,
}: Readonly<{ name: string; onClose: () => void }>) {
  const { t } = useTranslation('pluginProblems')
  const { data, error, isLoading } = usePluginDiagnostics(name)
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={t('outputTitle', { name })}
    >
      {isLoading ? <p className="text-sm">{t('loading')}</p> : null}
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message} {t('outputFailedHint')}
        </p>
      ) : null}
      {data ? (
        <div className="grid gap-2 text-sm">
          <p>{t('failures', { count: data.failures })}</p>
          {data.next_retry_at ? (
            <p>
              {t('nextRetry', {
                time: formatDateTime(new Date(data.next_retry_at)),
              })}
            </p>
          ) : null}
          {data.last_error ? (
            <p className="break-words">
              {t('lastError', { error: data.last_error })}
            </p>
          ) : null}
          {data.captured_at ? (
            <p>
              {t('capturedAt', {
                time: formatDateTime(new Date(data.captured_at)),
              })}
            </p>
          ) : null}
          {data.exit_code === undefined ? null : (
            <p>{t('exitCode', { code: data.exit_code })}</p>
          )}
          {data.output_withheld ? (
            <p role="status">{t('outputHidden')}</p>
          ) : data.output.length > 0 ? (
            <>
              {data.truncated ? (
                <p className="text-muted-foreground">{t('truncated')}</p>
              ) : null}
              <pre
                tabIndex={0}
                aria-label={t('outputTitle', { name })}
                className="max-h-80 overflow-auto rounded-md bg-muted p-3 text-xs break-all whitespace-pre-wrap"
              >
                {data.output.join('\n')}
              </pre>
            </>
          ) : (
            <p className="text-muted-foreground">{t('noOutput')}</p>
          )}
        </div>
      ) : null}
    </ModalShell>
  )
}

export default function PluginProblemsCard() {
  const { t } = useTranslation('pluginProblems')
  const qc = useQueryClient()
  const { data, error, refetch } = useQuery(attentionFeedQueryOptions())
  const feed = data ?? []
  const restart = useRestartPlugin()
  const refresh = useRefreshMarketplace()
  const [output, setOutput] = useState<string | null>(null)
  const items = feed.filter((i) => KINDS.includes(i.kind))
  if (data === undefined && error) {
    return (
      <LoadError
        title={t('title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  if (items.length === 0) return null

  const reload = () =>
    void qc.invalidateQueries({ queryKey: attentionFeedKeys.all })

  const text = (i: AttentionFeedItem) => {
    const name = i.params?.name ?? i.subject
    switch (i.kind) {
      case 'plugin_down':
        return t('down', { name })
      case 'plugin_key_untrusted':
        return t('untrusted', { name })
      case 'plugin_source_failing':
        return i.params?.saved_at
          ? t('sourceSaved', {
              name,
              time: formatDateTime(new Date(i.params.saved_at)),
            })
          : t('source', { name })
      default:
        return t('updates', { names: i.params?.names ?? '' })
    }
  }

  const actions = (i: AttentionFeedItem) => {
    const name = i.params?.name ?? i.subject
    switch (i.kind) {
      case 'plugin_down':
        return (
          <>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => setOutput(name)}
            >
              {t('showOutput')}
            </Button>
            <Button
              type="button"
              size="sm"
              disabled={restart.isPending}
              onClick={() =>
                restart.mutate(name, {
                  onSuccess: () =>
                    toast.add({
                      type: 'success',
                      title: t('restarted', { name }),
                    }),
                  onSettled: reload,
                })
              }
            >
              {t('restart')}
            </Button>
          </>
        )
      case 'plugin_key_untrusted':
        return (
          <Button
            type="button"
            size="sm"
            onClick={() => openSection('plugin-trusted-keys')}
          >
            {t('openKeys')}
          </Button>
        )
      case 'plugin_source_failing':
        return (
          <Button
            type="button"
            size="sm"
            disabled={refresh.isPending}
            onClick={() =>
              refresh.mutate(i.params?.source_id ?? '', { onSettled: reload })
            }
          >
            {t('checkAgain')}
          </Button>
        )
      default:
        return (
          <Button
            type="button"
            size="sm"
            onClick={() => openSection('marketplace')}
          >
            {t('reviewUpdates')}
          </Button>
        )
    }
  }

  const failed = restart.error ?? refresh.error

  return (
    <section
      aria-label={t('title')}
      className="grid gap-2 rounded-lg border bg-card p-4 text-sm"
    >
      <h2 className="font-medium">{t('title')}</h2>
      <ul className="grid gap-2">
        {items.map((i) => (
          <li
            key={i.id}
            className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between"
          >
            <TruncatedText text={text(i)} className="min-w-0" />
            <div className="flex flex-wrap gap-2">{actions(i)}</div>
          </li>
        ))}
      </ul>
      {failed ? (
        <p role="alert" className="text-destructive">
          {failed.message} {t('actionFailedHint')}
        </p>
      ) : null}
      {output !== null ? (
        <OutputDialog name={output} onClose={() => setOutput(null)} />
      ) : null}
    </section>
  )
}

// ref: 971d9a176977
