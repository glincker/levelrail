import { useState, type FormEvent } from 'react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import {
  rulesReq,
  useDoFirewall,
  type DoItem,
  type DoRule,
} from '@/queries/digitaloceanHub'
import { DoWriteFlow } from './DoWriteFlow'
import { ruleText, splitList, useDoT } from './doFormat'
import { RulesDiff } from './planDiff'

type Dir = 'inbound' | 'outbound'
interface Added {
  direction: Dir
  rule: DoRule
}

// Prefilled so adding the common rule is one click; the plan shows it before it applies.
const NEW_RULE = {
  direction: 'inbound',
  protocol: 'tcp',
  ports: '443',
  peers: '0.0.0.0/0, ::/0',
}

export function FirewallSheet({
  item,
  onClose,
}: Readonly<{ item: DoItem; onClose: () => void }>) {
  const t = useDoT()
  const fw = useDoFirewall(item.id)
  const [dropped, setDropped] = useState<ReadonlySet<string>>(new Set())
  const [added, setAdded] = useState<Added[]>([])
  const [form, setForm] = useState(NEW_RULE)
  const [previewing, setPreviewing] = useState(false)
  const current = fw.data?.current
  const lists: Record<Dir, DoRule[]> = {
    inbound: current?.inbound_rules ?? [],
    outbound: current?.outbound_rules ?? [],
  }
  const next = (d: Dir) => [
    ...lists[d].filter((_, i) => !dropped.has(`${d}:${i}`)),
    ...added.filter((a) => a.direction === d).map((a) => a.rule),
  ]
  const pending = dropped.size + added.length
  const takesPort = form.protocol !== 'icmp'
  const peers = splitList(form.peers)

  const toggle = (key: string) =>
    setDropped((prev) => {
      const n = new Set(prev)
      if (n.has(key)) n.delete(key)
      else n.add(key)
      return n
    })

  const addRule = (e: FormEvent) => {
    e.preventDefault()
    if (peers.length === 0 || (takesPort && !form.ports.trim())) return
    const target = { addresses: peers }
    const rule: DoRule = {
      protocol: form.protocol,
      ...(takesPort ? { ports: form.ports.trim() } : {}),
      ...(form.direction === 'inbound'
        ? { sources: target }
        : { destinations: target }),
    }
    setAdded((a) => [...a, { direction: form.direction as Dir, rule }])
  }

  const reset = () => {
    setPreviewing(false)
    setDropped(new Set())
    setAdded([])
  }

  const section = (d: Dir) => (
    <ul aria-label={t(`firewall.${d}`)} className="grid gap-1">
      {lists[d].map((r, i) => {
        const key = `${d}:${i}`
        const gone = dropped.has(key)
        return (
          <li
            key={key}
            className="flex items-center justify-between gap-2 rounded-md border border-border px-2 py-1 text-xs"
          >
            <span className={gone ? 'font-mono line-through' : 'font-mono'}>
              {ruleText(r, d, t)}
            </span>
            <Button
              type="button"
              size="xs"
              variant="ghost"
              aria-pressed={gone}
              disabled={previewing}
              onClick={() => toggle(key)}
            >
              {gone ? t('firewall.keep') : t('firewall.remove')}
            </Button>
          </li>
        )
      })}
      {added
        .filter((a) => a.direction === d)
        .map((a, i) => (
          <li
            key={`new${i}`}
            className="flex items-center justify-between gap-2 rounded-md border border-dashed border-border px-2 py-1 text-xs"
          >
            <span className="font-mono text-tone-success">
              {ruleText(a.rule, d, t)}
            </span>
            <Button
              type="button"
              size="xs"
              variant="ghost"
              disabled={previewing}
              onClick={() => setAdded((all) => all.filter((x) => x !== a))}
            >
              {t('firewall.discard')}
            </Button>
          </li>
        ))}
    </ul>
  )

  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="sm:max-w-xl">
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
          ) : (
            <>
              {section('inbound')}
              {section('outbound')}
              <form
                onSubmit={addRule}
                aria-label={t('firewall.addRule')}
                className="flex flex-wrap items-end gap-2"
              >
                <label className="grid gap-1 text-xs text-muted-foreground">
                  {t('firewall.direction')}
                  <NativeSelect
                    value={form.direction}
                    disabled={previewing}
                    onChange={(e) =>
                      setForm({ ...form, direction: e.target.value })
                    }
                    className="h-8"
                  >
                    <option value="inbound">{t('rules.in')}</option>
                    <option value="outbound">{t('rules.out')}</option>
                  </NativeSelect>
                </label>
                <label className="grid gap-1 text-xs text-muted-foreground">
                  {t('firewall.protocol')}
                  <NativeSelect
                    value={form.protocol}
                    disabled={previewing}
                    onChange={(e) =>
                      setForm({ ...form, protocol: e.target.value })
                    }
                    className="h-8"
                  >
                    <option value="tcp">tcp</option>
                    <option value="udp">udp</option>
                    <option value="icmp">icmp</option>
                  </NativeSelect>
                </label>
                {takesPort ? (
                  <label className="grid w-24 gap-1 text-xs text-muted-foreground">
                    {t('firewall.ports')}
                    <Input
                      value={form.ports}
                      disabled={previewing}
                      onChange={(e) =>
                        setForm({ ...form, ports: e.target.value })
                      }
                      className="h-8 font-mono text-sm"
                    />
                  </label>
                ) : null}
                <label className="grid min-w-40 flex-1 gap-1 text-xs text-muted-foreground">
                  {t('firewall.peers')}
                  <Input
                    value={form.peers}
                    disabled={previewing}
                    spellCheck={false}
                    onChange={(e) =>
                      setForm({ ...form, peers: e.target.value })
                    }
                    className="h-8 font-mono text-sm"
                  />
                </label>
                <Button
                  type="submit"
                  size="sm"
                  variant="outline"
                  disabled={previewing || peers.length === 0}
                >
                  {t('firewall.add')}
                </Button>
              </form>
            </>
          )}
          {!previewing && pending > 0 ? (
            <div className="flex items-center justify-end gap-2">
              <Badge variant="warning">
                {t('firewall.pending', { count: pending })}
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
            <DoWriteFlow
              req={rulesReq(item.id, next('inbound'), next('outbound'))}
              applyLabel={t('firewall.apply')}
              destructive={dropped.size > 0}
              diff={(p) => <RulesDiff plan={p} t={t} />}
              onClose={reset}
            />
          ) : null}
        </div>
      </SheetContent>
    </Sheet>
  )
}

// ref: 81be6023c267
