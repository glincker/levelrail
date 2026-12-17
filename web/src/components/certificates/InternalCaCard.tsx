import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ApiError } from '../../lib/apiError'
import { activeClient } from '../../lib/cliCommand'
import {
  INTERNAL_CA_FILE,
  INTERNAL_CA_TRUST_STEPS,
  internalCaCommands,
} from '../../lib/certHub'
import { downloadText } from '../../lib/sqlConsole/export'
import { internalCaQueryOptions } from '../../queries/internalCa'
import { CommandBlock } from '../ui/code-block'
import { formatDay } from './trustedCaDates'
import { Summary } from '@/components/ui/summary'

/** The built-in CA's root: fingerprint, download and how to trust it. */
export function InternalCaCard() {
  const { t, i18n } = useTranslation('https')
  const ca = useQuery(internalCaQueryOptions())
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
          <Button
            size="sm"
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
        ) : null}
      </div>
      {ca.isPending ? (
        <p role="status" className="text-xs text-muted-foreground">
          {t('internalCa.loading')}
        </p>
      ) : null}
      {ca.isError ? (
        <p
          role={missing ? 'status' : 'alert'}
          className="text-xs text-muted-foreground"
        >
          {missing ? t('internalCa.none') : ca.error.message}
        </p>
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
          <details>
            <Summary className="text-xs font-medium">
              {t('internalCa.trust')}
            </Summary>
            <div className="mt-2 space-y-2">
              {INTERNAL_CA_TRUST_STEPS.map((s) => (
                <div key={s.os} className="space-y-1">
                  <p className="text-xs font-medium text-muted-foreground">
                    {t(`internalCa.os.${s.os}`)}
                  </p>
                  {s.commands.map((c) => (
                    <CommandBlock
                      key={c}
                      code={c}
                      wrap
                      className="p-1.5 text-xs"
                    />
                  ))}
                </div>
              ))}
              <p className="text-xs text-muted-foreground">
                {t('internalCa.firefox')}
              </p>
              {internalCaCommands(activeClient()).map((c) => (
                <CommandBlock
                  key={c.id}
                  code={c.command}
                  wrap
                  className="p-1.5 text-xs"
                />
              ))}
            </div>
          </details>
        </>
      ) : null}
    </section>
  )
}

// ref: 9d6a1a678652
