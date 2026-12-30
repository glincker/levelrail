import { logTone } from '../lib/logTone'
import { useTranslation } from 'react-i18next'
import { useDeployDetail } from '../queries/deployDetail'
import type { ContainerExit } from '../types/containerExit'
import { ContainerExitBanner } from './ContainerExitBanner'
import { DebugCopyButton } from './debugCopy/DebugCopyButton'

export function DeployExitBody({ exit }: { exit: ContainerExit }) {
  const { t } = useTranslation('observability')
  return (
    <section aria-label={t('containerExit.deployTitle')} className="space-y-3">
      <div>
        <h2 className="text-(length:--glinr-type-size-section) font-(weight:--glinr-type-heading-weight) text-foreground">
          {t('containerExit.deployTitle')}
        </h2>
        <p className="mt-1 text-sm text-muted-foreground">
          {t('containerExit.deploySummary', { container: exit.container })}
        </p>
      </div>
      <ContainerExitBanner
        exitCode={exit.exit_code}
        oomKilled={exit.oom_killed}
        finishedAt={exit.finished_at ?? exit.captured_at}
        message={exit.message}
        reason={exit.reason}
        showHint
      />
      {exit.lines.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('containerExit.noLines')}
        </p>
      ) : (
        <>
          <p className="text-xs text-muted-foreground">
            {t('containerExit.showing', { count: exit.lines.length })}
          </p>
          <pre
            tabIndex={0}
            aria-label={t('containerExit.linesLabel')}
            className="max-h-72 overflow-auto rounded-lg border border-glinr-code-border bg-glinr-code-bg p-3 font-mono text-xs leading-5 text-glinr-code-fg"
          >
            {exit.lines.map((l, i) => (
              <span
                key={`${l.timestamp}-${i}`}
                className={`block border-l-2 pl-2 whitespace-pre-wrap ${
                  logTone(l.stream, l.message) === 'error'
                    ? 'border-glinr-code-log-error-border bg-glinr-code-log-error-bg text-glinr-code-log-error'
                    : 'border-transparent'
                }`}
              >
                {l.message}
              </span>
            ))}
          </pre>
        </>
      )}
    </section>
  )
}

// The captured exit of a failed deploy's container; renders nothing for a
// deploy that did not fail that way.
export function DeployExitCard({
  appName,
  deployId,
  failed,
}: {
  appName: string
  deployId: string
  failed: boolean
}) {
  const { data } = useDeployDetail(appName, deployId, failed)
  if (!failed || !data?.exit) {
    return null
  }
  return (
    <div className="space-y-3">
      <DeployExitBody exit={data.exit} />
      <DebugCopyButton appName={appName} deployId={deployId} />
    </div>
  )
}
