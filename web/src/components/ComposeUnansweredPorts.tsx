import { useTranslation } from 'react-i18next'
import {
  useComposePreview,
  useComposeRevision,
  useComposeStack,
} from '../queries/composeStack'
import type { PortChoice } from '../types/composeChoices'
import { portKey } from '../lib/composeChoices'
import { Button } from './ui/button'

// A skipped port has no saved answer, so only the compose file still knows it.
export function ComposeUnansweredPorts({
  appId,
  stored,
  selected,
  onToggle,
}: {
  appId: string
  stored: PortChoice[]
  selected: Map<string, PortChoice>
  onToggle: (choice: PortChoice) => void
}) {
  const { t } = useTranslation('compose')
  const stack = useComposeStack(appId)
  const revision = useComposeRevision(appId, stack.data?.revision)
  const preview = useComposePreview(
    revision.data?.compose ?? '',
    revision.data?.profiles ?? [],
    appId,
  )
  const error = stack.error ?? revision.error ?? preview.error
  if (error) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {error.message}
      </p>
    )
  }
  const saved = new Set(stored.map(portKey))
  const ports = (preview.data?.services ?? [])
    .flatMap((s) => s.ports ?? [])
    .filter((p) => !p.choice && !saved.has(portKey(p.suggestion)))
  if (ports.length === 0) return null

  return (
    <section className="grid gap-2">
      <h3 className="text-sm font-medium">{t('choices.unsavedTitle')}</h3>
      <p className="text-sm text-muted-foreground">
        {t('choices.unsavedHint')}
      </p>
      <ul aria-label={t('choices.unsavedTitle')} className="grid gap-2">
        {ports.map(({ suggestion }) => {
          const { service, container_port, protocol } = suggestion
          const key = portKey(suggestion)
          return (
            <li key={key} className="flex items-center justify-between gap-3">
              <span className="font-mono text-sm">{key}</span>
              <Button
                type="button"
                variant="outline"
                size="sm"
                aria-pressed={selected.has(key)}
                aria-label={t('choices.restoreFor', { port: key })}
                onClick={() => {
                  onToggle({ service, container_port, protocol, mode: 'file' })
                }}
              >
                {t('choices.restore')}
              </Button>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

// ref: 5a2a65d5d354
