import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDownGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useCloudflareTunnelLogs } from '../../queries/cloudflareTunnel'

// Fetched only when opened: reading connector logs needs the root ability.
export function TunnelLogs() {
  const { t } = useTranslation('cloudflareTunnel')
  const [open, setOpen] = useState(false)
  const { data, error, isFetching, refetch } = useCloudflareTunnelLogs(open)

  return (
    <div>
      <div className="flex min-h-11 flex-wrap items-center gap-2">
        <button
          type="button"
          aria-expanded={open}
          aria-controls="cloudflare-tunnel-logs"
          onClick={() => {
            setOpen((v) => !v)
          }}
          className="flex min-h-11 flex-1 items-center gap-1.5 rounded-md text-left text-sm font-medium text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        >
          <ChevronDownGlassIcon
            aria-hidden="true"
            className={cn(
              'size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none',
              !open && '-rotate-90',
            )}
          />
          {open ? t('logs.hide') : t('logs.show')}
        </button>
        {open ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={isFetching}
            onClick={() => void refetch()}
          >
            {isFetching ? t('logs.loading') : t('logs.refresh')}
          </Button>
        ) : null}
      </div>
      <div id="cloudflare-tunnel-logs" hidden={!open}>
        {error ? (
          <Alert variant="destructive">
            <AlertDescription>{error.message}</AlertDescription>
          </Alert>
        ) : data?.available && data.logs ? (
          <pre
            role="log"
            tabIndex={0}
            aria-label={t('logs.label')}
            className="max-h-80 overflow-auto rounded-lg border border-glinr-code-border bg-glinr-code-bg p-3 font-mono text-xs break-all whitespace-pre-wrap text-glinr-code-fg focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          >
            {data.logs}
          </pre>
        ) : data ? (
          <p className="text-sm text-muted-foreground">
            {data.available ? t('logs.empty') : t('logs.unavailable')}
          </p>
        ) : null}
      </div>
    </div>
  )
}

// ref: 9431696169fb
