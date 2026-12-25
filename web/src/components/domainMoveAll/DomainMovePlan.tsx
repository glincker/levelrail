import { useTranslation } from 'react-i18next'
import { TruncatedText } from '@/components/ui/TruncatedText'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import type { MovePlan } from '../../queries/domainMoves'

export function DomainMovePlan({ plan }: { plan: MovePlan }) {
  const { t } = useTranslation('domainMoveAll')
  const hosts = plan.hosts ?? []
  const apps = plan.apps ?? []
  const list = (prefix: string, codes: string[] | null) =>
    (codes ?? []).map((c) => t(`${prefix}.${c}`)).join(', ')

  if (hosts.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        {t('nothing', { from: plan.from })}
      </p>
    )
  }
  return (
    <div className="space-y-4" aria-live="polite">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('col.app')}</TableHead>
            <TableHead>{t('col.host')}</TableHead>
            <TableHead>{t('col.dns')}</TableHead>
            <TableHead>{t('col.what')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {hosts.map((h) => (
            <TableRow key={h.old_host}>
              <TableCell>
                <TruncatedText text={h.app} className="block max-w-32" />
              </TableCell>
              <TableCell className="font-mono text-xs break-all">
                {h.old_host} {'->'} {h.new_host}
              </TableCell>
              <TableCell className="text-xs whitespace-normal">
                {h.dns ? t(`dns.${h.dns}`) : null}
                {h.record_by ? (
                  <span className="block text-muted-foreground">
                    {t(`recordBy.${h.record_by}`, {
                      addresses: (h.record_addresses ?? []).join(', '),
                    })}
                  </span>
                ) : null}
              </TableCell>
              <TableCell className="text-xs whitespace-normal">
                {(h.blockers ?? []).length > 0 ? (
                  <span className="text-destructive">
                    {t('leftOut', { reasons: list('reason', h.blockers) })}
                  </span>
                ) : (
                  <>
                    {(h.settings_copied ?? []).length > 0 ? (
                      <span className="block">
                        {t('copied', {
                          settings: list('setting', h.settings_copied),
                        })}
                      </span>
                    ) : null}
                    {(h.settings_not_copied ?? []).length > 0 ? (
                      <span className="block text-muted-foreground">
                        {t('notCopied', {
                          settings: list('setting', h.settings_not_copied),
                        })}
                      </span>
                    ) : null}
                  </>
                )}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      <ul className="space-y-1 text-xs">
        {apps.map((a) => (
          <li key={a.app} className="break-words">
            <span className="font-medium">{a.app}</span>
            {(a.blockers ?? []).length > 0 ? (
              <span className="ml-2 text-destructive">
                {t('leftOut', { reasons: list('reason', a.blockers) })}
              </span>
            ) : (a.variables ?? []).length > 0 ? (
              <span className="ml-2">
                {t('variables', { names: (a.variables ?? []).join(', ') })}
              </span>
            ) : null}
            {(a.email_addresses_not_changed ?? []).length > 0 ? (
              <span className="ml-2 text-muted-foreground">
                {t('emails', {
                  names: (a.email_addresses_not_changed ?? []).join(', '),
                })}
              </span>
            ) : null}
            {(a.secrets_not_checked ?? []).length > 0 ? (
              <span className="ml-2 text-muted-foreground">
                {t('secrets', {
                  names: (a.secrets_not_checked ?? []).join(', '),
                })}
              </span>
            ) : null}
          </li>
        ))}
      </ul>
      {plan.hidden_apps > 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('hidden', { count: plan.hidden_apps })}
        </p>
      ) : null}
      {(plan.mail_domains_not_changed ?? []).length > 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('mail', {
            domains: (plan.mail_domains_not_changed ?? []).join(', '),
          })}
        </p>
      ) : null}
      <p className="text-xs text-muted-foreground">
        {t('yourself', { from: plan.from })}
      </p>
    </div>
  )
}

// ref: 6e1e93384f40
