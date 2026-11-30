import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CodeBlock, CommandBlock } from '@/components/ui/code-block'
import { formatAbsoluteTime, formatRelativeTime } from '@/lib/relativeTime'

export interface AgentManifest {
  name: string
  manifest: string
  expiresAt: string
}

function saveYaml(file: string, text: string) {
  const url = URL.createObjectURL(
    new Blob([text], { type: 'application/yaml' }),
  )
  const a = document.createElement('a')
  a.href = url
  a.download = file
  a.click()
  URL.revokeObjectURL(url)
}

// Lives only in the parent's component state; onClose drops it for good.
export function AgentManifestStep({
  manifest,
  onClose,
}: Readonly<{ manifest: AgentManifest; onClose: () => void }>) {
  const { t } = useTranslation('clusters')
  const file = `${manifest.name}-agent.yaml`

  return (
    <section
      aria-label={t('agent.manifest.title', { name: manifest.name })}
      className="flex flex-col gap-3 rounded-lg border border-border bg-card p-3"
    >
      <h2 className="text-sm font-semibold">
        {t('agent.manifest.title', { name: manifest.name })}
      </h2>
      <p role="alert" className="text-sm text-destructive">
        {t('agent.manifest.once')}
      </p>
      <CodeBlock
        code={manifest.manifest}
        language="yaml"
        title={file}
        label={t('agent.manifest.label')}
        maxHeight="lg"
        actions={
          <Button
            type="button"
            size="xs"
            variant="ghost"
            onClick={() => {
              saveYaml(file, manifest.manifest)
            }}
          >
            <DownloadGlassIcon size="1.4em" aria-hidden="true" />
            {t('agent.manifest.download')}
          </Button>
        }
      />
      <p className="text-sm">{t('agent.manifest.apply')}</p>
      <CommandBlock code={`kubectl apply -f ${file}`} />
      <p className="text-xs text-muted-foreground">
        {t('agent.manifest.expires', {
          relative: formatRelativeTime(manifest.expiresAt),
          absolute: formatAbsoluteTime(manifest.expiresAt),
        })}
      </p>
      <p className="text-xs text-muted-foreground">
        {t('agent.manifest.remove')}
      </p>
      <div className="flex justify-end">
        <Button type="button" size="sm" onClick={onClose}>
          {t('agent.manifest.close')}
        </Button>
      </div>
    </section>
  )
}
