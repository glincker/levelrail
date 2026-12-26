import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'

export interface CliStep {
  label?: string
  command: string
}

export function CliLine({ step }: { step: CliStep }) {
  const { t } = useTranslation('fixit', { useSuspense: false })
  const [copied, setCopied] = useState(false)
  return (
    <div className="space-y-1">
      {step.label ? (
        <p className="text-xs text-muted-foreground">{step.label}</p>
      ) : null}
      <div className="flex items-start gap-2">
        <code className="min-w-0 flex-1 overflow-x-auto rounded-md bg-muted px-2.5 py-2 font-mono text-xs whitespace-pre-wrap break-all">
          {step.command}
        </code>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="shrink-0"
          onClick={() => {
            void copyText(step.command, () => {
              setCopied(true)
            })
          }}
        >
          {copied ? (
            <CheckGlassIcon size="1.4em" />
          ) : (
            <CopyGlassIcon size="1.4em" />
          )}
          {copied ? t('copied') : t('copy')}
        </Button>
      </div>
    </div>
  )
}

/** FixCli is the secondary "Fix via CLI" block, under the primary fix action. */
export function FixCli({ steps }: { steps: CliStep[] }) {
  const { t } = useTranslation('fixit', { useSuspense: false })
  if (steps.length === 0) return null
  return (
    <div
      role="group"
      aria-label={t('cli.summary')}
      className="space-y-2 rounded-md border border-border/60 p-2.5"
    >
      <p className="text-xs font-medium text-muted-foreground">
        {t('cli.summary')}
      </p>
      <p className="text-xs text-muted-foreground">{t('cli.hint')}</p>
      {steps.map((step) => (
        <CliLine key={step.command} step={step} />
      ))}
    </div>
  )
}
