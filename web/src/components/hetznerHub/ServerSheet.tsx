import { useState } from 'react'
import {
  PlayGlassIcon,
  PowerOffGlassIcon,
  RefreshCwGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { formatRelativeTime } from '@/lib/relativeTime'
import {
  planServerAction,
  planServerDelete,
  planServerLabels,
  type ApplyVars,
  type HetznerItem,
  type HetznerPlan,
  type ServerVerb,
} from '@/queries/hetznerHub'
import { StatusChip } from './StatusChip'
import { DeleteDiff, LabelsDiff, ServerActionDiff } from './planDiff'
import { labelsToText, parseLabels, useHetznerT } from './hetznerFormat'
import { WriteFlow } from './WriteFlow'

type Op =
  | { kind: 'action'; verb: ServerVerb }
  | { kind: 'delete' }
  | { kind: 'labels'; labels: Record<string, string> }

const FACTS = [
  'server_type',
  'ipv4',
  'ipv6',
  'image',
  'private_ip',
  'volumes',
  'firewalls',
] as const

export function ServerSheet({
  item,
  onClose,
}: Readonly<{ item: HetznerItem; onClose: () => void }>) {
  const t = useHetznerT()
  const [op, setOp] = useState<Op | null>(null)
  const [text, setText] = useState(labelsToText(item.labels))
  const [labelError, setLabelError] = useState(false)
  const attrs = item.attrs ?? {}

  const previewLabels = () => {
    const labels = parseLabels(text)
    setLabelError(labels === null)
    if (labels) setOp({ kind: 'labels', labels })
  }

  const flow = (() => {
    if (!op) return null
    const base = { onClose: () => setOp(null) }
    if (op.kind === 'action') {
      return (
        <WriteFlow
          {...base}
          planKey={`${item.id}:${op.verb}`}
          plan={() => planServerAction(item.id, op.verb)}
          apply={(): ApplyVars => ({
            op: 'action',
            id: item.id,
            verb: op.verb,
          })}
          applyLabel={t(`verb.${op.verb}`)}
          diff={(p: HetznerPlan) => (
            <ServerActionDiff plan={p} verb={op.verb} t={t} />
          )}
        />
      )
    }
    if (op.kind === 'delete') {
      return (
        <WriteFlow
          {...base}
          planKey={`${item.id}:delete`}
          plan={() => planServerDelete(item.id)}
          apply={(typed): ApplyVars => ({
            op: 'delete',
            id: item.id,
            confirm: typed,
          })}
          applyLabel={t('verb.delete')}
          destructive
          confirmName={item.name}
          diff={(p) => <DeleteDiff plan={p} t={t} />}
        />
      )
    }
    return (
      <WriteFlow
        {...base}
        planKey={`${item.id}:labels:${JSON.stringify(op.labels)}`}
        plan={() => planServerLabels(item.id, op.labels)}
        apply={(): ApplyVars => ({
          op: 'labels',
          id: item.id,
          labels: op.labels,
        })}
        applyLabel={t('labels.apply')}
        diff={(p) => <LabelsDiff plan={p} t={t} />}
      />
    )
  })()

  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="sm:max-w-lg">
        <SheetHeader>
          <SheetTitle className="flex items-center gap-2">
            {item.name}
            <StatusChip status={item.status} />
          </SheetTitle>
          <SheetDescription>{t('server.description')}</SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">
          <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
            <dt className="text-muted-foreground">{t('col.location')}</dt>
            <dd>{item.location || '-'}</dd>
            {FACTS.filter((k) => attrs[k]).map((k) => (
              <div key={k} className="contents">
                <dt className="text-muted-foreground">{t(`attr.${k}`)}</dt>
                <dd className="font-mono break-all">{attrs[k]}</dd>
              </div>
            ))}
            <dt className="text-muted-foreground">{t('col.created')}</dt>
            <dd>{formatRelativeTime(item.created_at)}</dd>
          </dl>
          <div
            role="group"
            aria-label={t('server.actions')}
            className="flex flex-wrap gap-2"
          >
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={op !== null}
              onClick={() => setOp({ kind: 'action', verb: 'poweron' })}
            >
              <PlayGlassIcon className="size-4" />
              {t('verb.poweron')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={op !== null}
              onClick={() => setOp({ kind: 'action', verb: 'reboot' })}
            >
              <RefreshCwGlassIcon className="size-4" />
              {t('verb.reboot')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={op !== null}
              onClick={() => setOp({ kind: 'action', verb: 'shutdown' })}
            >
              <PowerOffGlassIcon className="size-4" />
              {t('verb.shutdown')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="destructive"
              disabled={op !== null}
              onClick={() => setOp({ kind: 'delete' })}
            >
              <TrashGlassIcon className="size-4" />
              {t('verb.delete')}
            </Button>
          </div>
          <div className="grid gap-1">
            <label
              htmlFor="hz-labels"
              className="text-xs text-muted-foreground"
            >
              {t('labels.title')}
            </label>
            <Textarea
              id="hz-labels"
              rows={3}
              value={text}
              spellCheck={false}
              disabled={op !== null}
              placeholder={t('labels.placeholder')}
              onChange={(e) => setText(e.target.value)}
              className="font-mono text-xs"
            />
            {labelError ? (
              <p role="alert" className="text-xs text-destructive">
                {t('labels.invalid')}
              </p>
            ) : null}
            <div className="flex justify-end">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={op !== null}
                onClick={previewLabels}
              >
                {t('labels.preview')}
              </Button>
            </div>
          </div>
          {flow}
        </div>
      </SheetContent>
    </Sheet>
  )
}

// ref: c5fd68aaffc9
