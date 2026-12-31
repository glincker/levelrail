import { useEffect, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { useCopy } from '../dns/useCopy'
import {
  checkAll,
  failureReason,
  pendingRecords,
  recordsZoneText,
  type CheckAllResult,
} from '../../lib/domainCheckAll'
import { fetchDiagnosis } from '../../queries/domainDiagnose'
import type { Domain } from '../../queries/domains'

function Results({ domains }: { domains: string[] }) {
  const { t } = useTranslation('domains')
  const { copied, copy } = useCopy()
  const [results, setResults] = useState<CheckAllResult[]>([])
  // The list is fixed for the life of the dialog, so a refetch does not restart it.
  const [targets] = useState(domains)

  useEffect(() => {
    const ctrl = new AbortController()
    void checkAll(
      targets,
      (d) => fetchDiagnosis(d, ctrl.signal),
      (r) => {
        setResults((prev) => [...prev.filter((p) => p.domain !== r.domain), r])
      },
      ctrl.signal,
    )
    return () => {
      ctrl.abort()
    }
  }, [targets])

  const failing = results
    .map((r) => ({ domain: r.domain, reason: failureReason(r) }))
    .filter((r) => r.reason !== undefined)
    .sort((a, b) => a.domain.localeCompare(b.domain))
  const records = pendingRecords(results)

  return (
    <div className="grid gap-3">
      <p className="text-sm font-medium" role="status">
        {results.length < targets.length
          ? t('checkAll.running', {
              done: results.length,
              total: targets.length,
            })
          : t('checkAll.summary', {
              ready: results.length - failing.length,
              failing: failing.length,
            })}
      </p>
      {failing.length > 0 ? (
        <ul className="divide-y rounded-lg border">
          {failing.map((f) => (
            <li key={f.domain} className="px-3 py-2 text-sm">
              <Link
                to="/domains/$domain"
                params={{ domain: f.domain }}
                search={{ app: '' }}
                className="font-medium wrap-anywhere underline-offset-4 hover:underline"
              >
                {f.domain}
              </Link>
              <p className="wrap-anywhere text-muted-foreground">{f.reason}</p>
            </li>
          ))}
        </ul>
      ) : null}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Link
          to="/domains/certificates"
          className="text-sm underline underline-offset-4"
        >
          {t('checkAll.certificates')}
        </Link>
        {records.length > 0 ? (
          <Button
            size="sm"
            variant="outline"
            disabled={results.length < targets.length}
            onClick={() => {
              copy('pending', recordsZoneText(records))
            }}
          >
            {copied
              ? t('checkAll.copied')
              : t('checkAll.copyPending', { count: records.length })}
          </Button>
        ) : null}
      </div>
    </div>
  )
}

export function CheckAllDomainsButton({ domains }: { domains: Domain[] }) {
  const { t } = useTranslation('domains')
  const [open, setOpen] = useState(false)
  const names = domains.filter((d) => !d.automatic).map((d) => d.domain)
  if (names.length === 0) return null
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        <ShieldCheckGlassIcon size="1.4em" aria-hidden="true" />
        {t('checkAll.button')}
      </Button>
      {open ? (
        <ModalShell
          open
          onOpenChange={setOpen}
          size="md"
          title={t('checkAll.button')}
          subtitle={t('checkAll.description')}
          focusBody
        >
          <Results domains={names} />
        </ModalShell>
      ) : null}
    </>
  )
}
