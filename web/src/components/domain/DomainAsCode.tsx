import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  CircleAlertGlassIcon,
  CodeGlassIcon,
  CopyGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { EmptyState } from '@/components/ui/empty-state'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ApiError } from '@/lib/apiError'
import { copyText } from '@/lib/clipboard'
import { domainExportQuery } from '../../queries/domainExport'

// Shows every proxy setting of a domain as the Domain document apply accepts.
export function DomainAsCode({ app, domain }: { app: string; domain: string }) {
  const t = useUntypedNamespaceT('proxyAsCode')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        <CodeGlassIcon className="size-4" aria-hidden="true" />
        {t('domain.open')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="lg"
        title={t('domain.title')}
        subtitle={t('domain.subtitle', { domain })}
      >
        {open ? <DomainCode app={app} domain={domain} /> : null}
      </ModalShell>
    </>
  )
}

function DomainCode({ app, domain }: { app: string; domain: string }) {
  const t = useUntypedNamespaceT('proxyAsCode')
  const { data, error, isLoading, refetch } = useQuery(
    domainExportQuery(app, domain),
  )
  if (isLoading) return <Skeleton className="h-64 w-full" />

  const file = data?.files?.[0]
  if (error || !file) {
    const status = error instanceof ApiError ? error.status : 0
    const denied = status === 403
    const off = status === 404 && error instanceof ApiError
    return (
      <EmptyState
        icon={<CircleAlertGlassIcon className="size-6 text-tone-danger" />}
        title={t(denied ? 'domain.deniedTitle' : 'domain.failedTitle')}
        description={
          denied
            ? t('domain.denied')
            : off
              ? t('domain.unavailable')
              : (error?.message ?? t('domain.empty'))
        }
        action={
          denied ? undefined : (
            <Button size="sm" variant="outline" onClick={() => void refetch()}>
              {t('domain.retry')}
            </Button>
          )
        }
      />
    )
  }

  const warnings = data.warnings ?? []
  return (
    <div className="space-y-3">
      <CodeBlock code={file.content} language="yaml" maxHeight="lg" />
      {warnings.length > 0 ? (
        <div role="note" className="space-y-1 text-sm text-muted-foreground">
          <p className="font-medium text-foreground">{t('domain.warnings')}</p>
          <ul className="list-disc space-y-1 ps-5">
            {warnings.map((w) => (
              <li key={w} className="break-words">
                {w}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      <ModalFooter status={t('domain.hint')}>
        <Button
          size="sm"
          onClick={() => {
            void copyText(file.content, undefined, {
              title: t('domain.copied'),
            })
          }}
        >
          <CopyGlassIcon className="size-4" aria-hidden="true" />
          {t('domain.copy')}
        </Button>
      </ModalFooter>
    </div>
  )
}

// ref: a6266593964d
