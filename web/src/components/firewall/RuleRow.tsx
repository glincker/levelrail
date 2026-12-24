import { useTranslation } from 'react-i18next'
import { EllipsisGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Switch } from '@/components/ui/switch'
import { ActionMenu, type ActionMenuItem } from '@/components/kit/ActionMenu'
import { Sparkline, StatusPill } from '@/components/kit'
import type { FwRule } from '../../queries/firewallEdge'
import { conditionText, scopedApp } from './firewallRuleModel'
import { ACTION_TONE, formatCount } from './firewallFormat'
import { ClipReveal } from '@/components/ui/ClipReveal'

/** RuleRow is one compact rule: position, name, what it matches, action, hits, an enabled switch and a menu. */
export function RuleRow({
  rule,
  actionLabel,
  menuItems,
  disabled,
  onToggle,
  selected,
  onSelect,
}: {
  rule: FwRule
  actionLabel: string
  menuItems: ActionMenuItem[]
  disabled?: boolean
  onToggle: (enabled: boolean) => void
  selected?: boolean
  onSelect?: (on: boolean) => void
}) {
  const { t } = useTranslation('firewall')
  const when = rule.conditions.map(conditionText).join(' AND ')
  const app = scopedApp(rule.scope)
  const scope = app ? t('editor.scopeApp', { app }) : rule.scope
  return (
    <div
      data-list-row
      className="flex flex-wrap items-center gap-x-3 gap-y-1 px-2 py-2 text-sm"
    >
      {onSelect ? (
        <Checkbox
          aria-label={t('list.selectRow', { name: rule.name })}
          checked={selected === true}
          onCheckedChange={onSelect}
        />
      ) : null}
      <span className="w-6 shrink-0 text-xs text-muted-foreground tabular-nums">
        {rule.position}
      </span>
      <div className="min-w-0 flex-1 basis-48">
        <p className="truncate font-medium">
          <ClipReveal text={rule.name} />
          {rule.name}
        </p>
        <p className="truncate font-mono text-xs text-muted-foreground">
          <ClipReveal text={when} />
          {when}
        </p>
      </div>
      {scope ? (
        <span className="max-w-40 truncate font-mono text-xs text-muted-foreground">
          <ClipReveal text={scope} />
          {scope}
        </span>
      ) : null}
      {rule.dry_run ? (
        <StatusPill tone="info" label={t('rules.trying')} size="sm" />
      ) : null}
      <StatusPill
        tone={ACTION_TONE[rule.action]}
        label={actionLabel}
        size="sm"
      />
      <span
        className="w-12 text-right font-medium tabular-nums"
        title={t('rules.hitsTitle')}
      >
        {formatCount(rule.hits.total)}
      </span>
      <Sparkline
        values={rule.hits.sparkline}
        width={64}
        height={20}
        ariaLabel={t('rules.hitsSpark', { name: rule.name })}
      />
      <Switch
        size="sm"
        checked={rule.enabled}
        disabled={disabled}
        aria-label={t('rules.enabledFor', { name: rule.name })}
        onCheckedChange={onToggle}
      />
      <ActionMenu
        trigger={
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t('rules.actionsFor', { name: rule.name })}
          >
            <EllipsisGlassIcon size="1.4em" />
          </Button>
        }
        items={menuItems}
      />
    </div>
  )
}
