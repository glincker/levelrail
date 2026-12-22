import { useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import {
  planFirewallRules,
  useHetznerFirewall,
  type HetznerItem,
  type HetznerRule,
} from '@/queries/hetznerHub'
import { ruleText, useHetznerT } from './hetznerFormat'
import { RulesDiff } from './planDiff'
import { WriteFlow } from './WriteFlow'
import { TruncatedText } from '@/components/ui/TruncatedText'

export function FirewallSheet({
  item,
  onClose,
}: Readonly<{ item: HetznerItem; onClose: () => void }>) {
  const t = useHetznerT()
  const fw = useHetznerFirewall(item.id)
  const [dropped, setDropped] = useState<ReadonlySet<number>>(new Set())
  const [previewing, setPreviewing] = useState(false)
  const rules: HetznerRule[] = fw.data?.current.rules ?? []
  const remaining = rules.filter((_, i) => !dropped.has(i))

  const toggle = (i: number) =>
    setDropped((prev) => {
      const next = new Set(prev)
      if (next.has(i)) next.delete(i)
      else next.add(i)
      return next
    })

  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="sm:max-w-lg">
        <SheetHeader>
          <SheetTitle>{item.name}</SheetTitle>
          <SheetDescription>{t('firewall.description')}</SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">
          {fw.isPending ? (
            <p className="text-xs text-muted-foreground" aria-live="polite">
              {t('plan.checking')}
            </p>
          ) : fw.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {fw.error.message}
            </p>
          ) : rules.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('firewall.empty')}
            </p>
          ) : (
            <ul aria-label={t('firewall.rules')} className="grid gap-1">
              {rules.map((r, i) => {
                const gone = dropped.has(i)
                return (
                  <li
                    key={`${r.direction}${r.protocol}${r.port ?? ''}${i}`}
                    className="flex items-center justify-between gap-2 rounded-md border border-border px-2 py-1 text-xs"
                  >
                    <span
                      className={gone ? 'font-mono line-through' : 'font-mono'}
                    >
                      {ruleText(r, t)}
                    </span>
                    {r.description ? (
                      <TruncatedText
                        as="span"
                        text={r.description}
                        className="hidden truncate text-muted-foreground sm:inline"
                      />
                    ) : null}
                    <Button
                      type="button"
                      size="xs"
                      variant="ghost"
                      aria-pressed={gone}
                      disabled={previewing}
                      onClick={() => toggle(i)}
                    >
                      {gone ? t('firewall.keep') : t('firewall.remove')}
                    </Button>
                  </li>
                )
              })}
            </ul>
          )}
          {!previewing && dropped.size > 0 ? (
            <div className="flex items-center justify-end gap-2">
              <Badge variant="warning">
                {t('firewall.pending', { count: dropped.size })}
              </Badge>
              <Button
                type="button"
                size="sm"
                onClick={() => setPreviewing(true)}
              >
                {t('firewall.preview')}
              </Button>
            </div>
          ) : null}
          {previewing ? (
            <WriteFlow
              planKey={`${item.id}:rules:${[...dropped].sort().join(',')}`}
              plan={() => planFirewallRules(item.id, remaining)}
              apply={() => ({ op: 'rules', id: item.id, rules: remaining })}
              applyLabel={t('firewall.apply')}
              destructive
              diff={(p) => <RulesDiff plan={p} t={t} />}
              onClose={() => {
                setPreviewing(false)
                setDropped(new Set())
              }}
            />
          ) : null}
        </div>
      </SheetContent>
    </Sheet>
  )
}

// ref: 4b919fcbb019
