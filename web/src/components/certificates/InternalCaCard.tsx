import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { LoadError } from '@/components/LoadError'
import { ApiError } from '../../lib/apiError'
import { INTERNAL_CA_FILE } from '../../lib/certHub'
import { downloadText } from '../../lib/sqlConsole/export'
import { internalCaQueryOptions } from '../../queries/internalCa'
import { CommandBlock } from '../ui/code-block'
import { formatDay } from './trustedCaDates'
import { InternalCaTrustDialog } from './InternalCaTrustDialog'

/** The built-in CA's root: fingerprint, download and how to trust it. */
export function InternalCaCard() {
  const { t, i18n } = useTranslation('internalCa')
  const ca = useQuery(internalCaQueryOptions())
  const [open, setOpen] = useState(false)
  const missing = ca.error instanceof ApiError && ca.error.status === 404
  return (
    <section
      aria-labelledby="internal-ca-title"
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="internal-ca-title" className="text-sm font-semibold">
          {t('internalCa.title')}
        </h2>
        {ca.data ? (
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                downloadText(
                  INTERNAL_CA_FILE,
                  'application/x-pem-file',
                  ca.data.pem,
                )
              }}
            >
              {t('internalCa.download', { file: INTERNAL_CA_FILE })}
            </Button>
            <Button
              size="sm"
              onClick={() => {
                setOpen(true)
              }}
            >
              {t('internalCa.device.open')}
            </Button>
          </div>
        ) : null}
      </div>
      {ca.isPending ? (
        <p role="status" className="text-xs text-muted-foreground">
          {t('internalCa.loading')}
        </p>
      ) : null}
      {ca.isError ? (
        missing ? (
          <p role="status" className="text-xs text-muted-foreground">
            {t('internalCa.none')}
          </p>
        ) : (
          <LoadError error={ca.error} onRetry={() => void ca.refetch()} />
        )
      ) : null}
      {ca.data ? (
        <>
          <p className="text-xs text-muted-foreground">
            {t('internalCa.expires', {
              date: formatDay(ca.data.not_after, i18n.language),
            })}
          </p>
          <CommandBlock
            code={ca.data.fingerprint_sha256}
            label={t('internalCa.fingerprint')}
            prompt={false}
            wrap
            className="p-1.5 text-xs"
          />
          <InternalCaTrustDialog
            ca={ca.data}
            open={open}
            onOpenChange={setOpen}
          />
        </>
      ) : null}
    </section>
  )
}

// ref: 9d6a1a678652
