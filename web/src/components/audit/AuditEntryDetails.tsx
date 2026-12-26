import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { resourceFromPath } from '@/lib/auditLabels'
import { CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { copyText } from '@/lib/clipboard'
import { formatDateTime } from '@/lib/formatDate'
import type { AuditLogEntry } from '../../queries/auditLog'

// Everything recorded for one row, including fields the table has no room for.
export function AuditEntryDetails({
  entry,
  onClose,
}: Readonly<{ entry: AuditLogEntry; onClose: () => void }>) {
  const { t } = useTranslation('auditLog')
  const resource = resourceFromPath(entry.path)
  const linkClass = 'text-foreground underline underline-offset-2'
  const fields: [string, string | undefined][] = [
    [t('table.time'), formatDateTime(new Date(entry.created_at))],
    [t('table.actor'), `${entry.actor_name} (${entry.actor_type})`],
    [t('details.actorId'), entry.actor_id],
    [t('details.onBehalfOf'), entry.on_behalf_of],
    [t('table.ability'), entry.ability],
    [t('details.event'), entry.action],
    [t('table.method'), entry.method],
    [t('table.path'), entry.path],
    [t('table.status'), String(entry.status_code)],
    [t('details.address'), entry.remote_addr],
    [t('table.client'), entry.client_kind],
    [t('table.agent'), entry.agent_name],
    [t('details.agentClient'), entry.agent_client],
    [t('details.entryId'), entry.id],
  ]
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('details.title')}
      footer={
        <Button
          type="button"
          variant="outline"
          onClick={() => {
            void copyText(JSON.stringify(entry, null, 2), undefined, {
              title: t('details.copied'),
            })
          }}
        >
          <CopyGlassIcon size="1.4em" aria-hidden="true" />
          {t('details.copy')}
        </Button>
      }
    >
      <dl className="grid gap-x-4 gap-y-1 sm:grid-cols-[10rem_minmax(0,1fr)]">
        {fields.map(([label, value]) =>
          value ? (
            <div key={label} className="contents">
              <dt className="text-muted-foreground">{label}</dt>
              <dd className="break-all">{value}</dd>
            </div>
          ) : null,
        )}
      </dl>
      {resource?.kind === 'app' ? (
        <p className="mt-3">
          <Link
            to="/apps/$name/overview"
            params={{ name: resource.name }}
            className={linkClass}
          >
            {t('details.openApp', { name: resource.name })}
          </Link>
        </p>
      ) : null}
      {resource?.kind === 'database' ? (
        <p className="mt-3">
          <Link
            to="/databases/$name"
            params={{ name: resource.name }}
            className={linkClass}
          >
            {t('details.openDatabase', { name: resource.name })}
          </Link>
        </p>
      ) : null}
    </ModalShell>
  )
}

// ref: f9f8a2253ac7
