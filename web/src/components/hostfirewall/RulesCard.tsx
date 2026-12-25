import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  BanGlassIcon,
  CircleCheckGlassIcon,
  EllipsisGlassIcon,
  ShieldGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DataListRow } from '@/components/ui/data-list-row'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { GlassTile } from '@/components/ui/glass-tile'
import { SectionCard } from '@/components/ui/section-card'
import { formatDateTime } from '@/lib/formatDate'
import { useFirewallRules } from '../../queries/firewallRules'
import type { FirewallRule } from '../../types/firewallRule'
import { AddFirewallRuleDialog } from './AddFirewallRuleDialog'
import { DeleteFirewallRuleDialog } from './DeleteFirewallRuleDialog'

export function RulesCard() {
  const { t } = useTranslation('settings')
  const { data: rules } = useFirewallRules()
  return (
    <SectionCard
      title={t('firewallRules.rulesTitle')}
      description={
        rules.length > 0
          ? t('firewallRules.rulesCount', { count: rules.length })
          : undefined
      }
    >
      {rules.length === 0 ? (
        <div className="flex flex-wrap items-center gap-3">
          <GlassTile tone="muted">
            <ShieldGlassIcon />
          </GlassTile>
          <div className="min-w-0 flex-1 basis-48">
            <p className="text-sm font-medium">
              {t('firewallRules.emptyTitle')}
            </p>
            <p className="text-xs text-muted-foreground">
              {t('firewallRules.emptyBody')}
            </p>
          </div>
          <AddFirewallRuleDialog />
        </div>
      ) : (
        <ul aria-label={t('a11y.tables.firewallRules', { ns: 'common' })}>
          {rules.map((rule) => (
            <FirewallRuleRow key={rule.id} rule={rule} />
          ))}
        </ul>
      )}
    </SectionCard>
  )
}

function FirewallRuleRow({ rule }: { rule: FirewallRule }) {
  const { t } = useTranslation('settings')
  const [removeOpen, setRemoveOpen] = useState(false)
  const target = `${rule.port}/${rule.protocol.toUpperCase()}`
  const deny = rule.action === 'deny'
  const subtitle = [
    rule.source_cidr || t('firewallRules.anywhere'),
    rule.label,
    formatDateTime(new Date(rule.created_at)),
  ]
    .filter(Boolean)
    .join(' · ')
  return (
    <>
      <DataListRow
        leading={
          <GlassTile tone={deny ? 'danger' : 'success'} size="sm">
            {deny ? <BanGlassIcon /> : <CircleCheckGlassIcon />}
          </GlassTile>
        }
        title={<span className="font-mono">{target}</span>}
        subtitle={subtitle}
        status={
          <Badge variant={deny ? 'destructive' : 'success'}>
            {deny ? t('firewallRules.deny') : t('firewallRules.allow')}
          </Badge>
        }
        menu={
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t('firewallRules.rowActions', { target })}
                />
              }
            >
              <EllipsisGlassIcon size="1.4em" />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem
                className="text-destructive"
                onClick={() => {
                  setRemoveOpen(true)
                }}
              >
                <TrashGlassIcon size="1.4em" aria-hidden="true" />
                {t('firewallRules.remove')}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        }
      />
      <DeleteFirewallRuleDialog
        rule={rule}
        open={removeOpen}
        onOpenChange={setRemoveOpen}
      />
    </>
  )
}
