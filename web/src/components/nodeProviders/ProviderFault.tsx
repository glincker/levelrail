import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useCopyToClipboard } from '@/hooks/useCopyToClipboard'
import { ErrorBoundary } from '../ErrorBoundary'

function FaultNotice({
  provider,
  error,
  asListItem,
}: {
  provider: string
  error: Error
  asListItem: boolean
}) {
  const { t } = useTranslation('cloudProvider')
  const { copied, copy } = useCopyToClipboard()
  const details = `provider: ${provider}\n${error.name}: ${error.message}`
  const body = (
    <div
      role="alert"
      className="flex min-w-0 items-center gap-2 rounded-lg border border-tone-warning-border bg-tone-warning-soft p-3 text-sm"
    >
      <TriangleAlertGlassIcon
        size="1.4em"
        aria-hidden="true"
        className="shrink-0 text-tone-warning"
      />
      <p className="min-w-0 flex-1">{t('fault.title', { provider })}</p>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          copy(details)
        }}
      >
        {copied ? t('fault.copied') : t('fault.copy')}
      </Button>
    </div>
  )
  return asListItem ? <li className="min-w-0">{body}</li> : body
}

export function ProviderFaultBoundary({
  provider,
  asListItem = false,
  children,
}: {
  provider: string
  asListItem?: boolean
  children: ReactNode
}) {
  return (
    <ErrorBoundary
      resetKeys={[provider]}
      fallback={(error) => (
        <FaultNotice
          provider={provider}
          error={error}
          asListItem={asListItem}
        />
      )}
    >
      {children}
    </ErrorBoundary>
  )
}

// ref: ccf19d9ca6de
