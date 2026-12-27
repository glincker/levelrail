import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'

export function CopyRow({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation('domains')
  const { copied, copy } = useCopyToClipboard()
  return (
    <div className="flex items-center gap-2 rounded-md border border-input bg-background p-1.5">
      <span className="w-12 shrink-0 text-xs font-medium text-muted-foreground">
        {label}
      </span>
      <code className="min-w-0 flex-1 text-xs break-all">{value}</code>
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label={
          copied
            ? t('addWizard.step2.copied', { label })
            : t('addWizard.step2.copy', { label })
        }
        onClick={() => {
          copy(value)
        }}
      >
        {copied ? (
          <CheckGlassIcon className="size-5" aria-hidden="true" />
        ) : (
          <CopyGlassIcon className="size-5" aria-hidden="true" />
        )}
      </Button>
    </div>
  )
}

// ref: fee3b2eff9a4
