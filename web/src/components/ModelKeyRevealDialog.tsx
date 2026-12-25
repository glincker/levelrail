import { useTranslation } from 'react-i18next'
import { copyText } from '@/lib/clipboard'
import { CopyGlassIcon, KeyGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { curlExample } from '../lib/modelKeyForm'

// Shows a model's API key exactly once. The server stores only a hash, so
// closing this dialog is the last chance to copy it.
export function ModelKeyRevealDialog({
  modelName,
  apiKey,
  baseUrl,
  onClose,
}: {
  modelName: string
  apiKey: string
  baseUrl?: string
  onClose: () => void
}) {
  const { t } = useTranslation('models')

  function copy(value: string, title: string) {
    void copyText(value, undefined, { title })
  }

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="md"
      keepOpenOnOutsidePress
      logo={<KeyGlassIcon className="size-5" aria-hidden="true" />}
      title={t('keyReveal.title', { name: modelName })}
      subtitle={t('keyReveal.description')}
    >
      <div className="space-y-3">
        <div className="flex items-center gap-2 rounded-md border border-border bg-muted p-2">
          <code
            className="min-w-0 flex-1 break-all font-mono text-xs"
            data-testid="model-api-key"
          >
            {apiKey}
          </code>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => {
              copy(apiKey, t('keyReveal.keyCopied'))
            }}
          >
            <CopyGlassIcon size="1.4em" aria-hidden="true" />
            {t('keyReveal.copy')}
          </Button>
        </div>
        {baseUrl ? (
          <div className="space-y-1">
            <span className="text-xs text-muted-foreground">
              {t('keyReveal.tryIt')}
            </span>
            <CodeBlock
              code={curlExample(baseUrl, apiKey)}
              language="bash"
              secret
            />
          </div>
        ) : null}
        {baseUrl ? (
          <p className="text-xs text-muted-foreground">
            {t('keyReveal.baseUrl')}{' '}
            <button
              type="button"
              className="font-mono underline"
              onClick={() => {
                copy(baseUrl, t('keyReveal.baseUrlCopied'))
              }}
            >
              {baseUrl}
            </button>
          </p>
        ) : (
          <p className="text-xs text-muted-foreground">
            {t('keyReveal.noHostname')}
          </p>
        )}
      </div>
      <ModalFooter>
        <Button type="button" onClick={onClose}>
          {t('keyReveal.saved')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}
