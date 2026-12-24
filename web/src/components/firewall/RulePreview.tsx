import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  usePreviewFirewallRule,
  type FwRuleInput,
} from '../../queries/firewallEdge'
import { useFirewallLabels } from './useFirewallLabels'

/** RulePreview replays recent requests against the unsaved rule and shows what it would have matched. */
export function RulePreview({
  rule,
  disabled,
}: {
  rule: () => FwRuleInput
  disabled: boolean
}) {
  const { t } = useTranslation('firewall')
  const labels = useFirewallLabels()
  const preview = usePreviewFirewallRule()
  const data = preview.data
  return (
    <div className="space-y-2">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={disabled || preview.isPending}
        onClick={() => preview.mutate(rule())}
      >
        {t('preview.run')}
      </Button>
      <div aria-live="polite" className="space-y-2 text-sm">
        {preview.error ? (
          <p className="text-destructive">{preview.error.message}</p>
        ) : null}
        {data && data.unsupported.length > 0 ? (
          <p className="text-muted-foreground">
            {t('preview.unsupported', {
              fields: data.unsupported.map((f) => labels.field[f]).join(', '),
            })}
          </p>
        ) : null}
        {data && data.unsupported.length === 0 ? (
          <>
            <p className="font-medium">
              {t('preview.matched', {
                count: data.matched,
                scanned: data.scanned,
              })}
            </p>
            {data.matched_ok > 0 ? (
              <p className="text-tone-warning">
                {t('preview.matchedOk', { count: data.matched_ok })}
              </p>
            ) : null}
            {data.samples.length > 0 ? (
              <ul
                aria-label={t('preview.samples')}
                className="space-y-1 font-mono text-xs text-muted-foreground"
              >
                {data.samples.map((s) => (
                  <li
                    key={`${s.method} ${s.host}${s.path}`}
                    className="flex gap-3"
                  >
                    <span className="w-10 shrink-0 text-right tabular-nums">
                      {s.count}
                    </span>
                    <span className="min-w-0 break-all">
                      {s.method} {s.host}
                      {s.path}
                    </span>
                  </li>
                ))}
              </ul>
            ) : null}
          </>
        ) : null}
      </div>
    </div>
  )
}
