import { useState, type FormEvent } from 'react'
import {
  CameraGlassIcon,
  PlayGlassIcon,
  PowerOffGlassIcon,
  RefreshCwGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { StatusChip } from '@/components/hetznerHub/StatusChip'
import { RelativeTime } from '@/components/kit/RelativeTime'
import {
  dropletActionReq,
  isDoTagsError,
  snapshotReq,
  tagsReq,
  type DoItem,
  type DropletVerb,
} from '@/queries/digitaloceanHub'
import { DoWriteFlow } from './DoWriteFlow'
import { splitList, useDoT } from './doFormat'
import { ActionDiff, TagsDiff } from './planDiff'

type Op =
  | { kind: 'action'; verb: DropletVerb }
  | { kind: 'snapshot'; name: string }
  | { kind: 'tags'; tags: string[] }

const FACTS = [
  'public_ipv4',
  'vcpus',
  'memory_mb',
  'disk_gb',
  'image',
  'volumes',
]
const VERBS: { verb: DropletVerb; destructive?: boolean }[] = [
  { verb: 'power_on' },
  { verb: 'reboot' },
  { verb: 'power_cycle' },
  { verb: 'shutdown' },
  { verb: 'power_off', destructive: true },
]

const stamp = () => new Date().toISOString().slice(0, 10)

function VerbIcon({ verb }: Readonly<{ verb: DropletVerb }>) {
  if (verb === 'power_on') return <PlayGlassIcon className="size-4" />
  if (verb === 'power_off' || verb === 'shutdown')
    return <PowerOffGlassIcon className="size-4" />
  return <RefreshCwGlassIcon className="size-4" />
}

export function DropletSheet({
  item,
  onClose,
}: Readonly<{ item: DoItem; onClose: () => void }>) {
  const t = useDoT()
  const [op, setOp] = useState<Op | null>(null)
  const [snap, setSnap] = useState(`${item.name}-${stamp()}`)
  const [tags, setTags] = useState((item.tags ?? []).join(', '))
  const attrs = item.attrs ?? {}
  const busy = op !== null

  const flow = (() => {
    if (!op) return null
    const close = () => setOp(null)
    if (op.kind === 'action') {
      return (
        <DoWriteFlow
          req={dropletActionReq(item.id, op.verb)}
          applyLabel={t(`verb.${op.verb}`)}
          destructive={op.verb === 'power_off'}
          onClose={close}
          diff={(p) => (
            <ActionDiff
              plan={p}
              label={t(`verb.${op.verb}`)}
              expect={t(`expect.${op.verb}`)}
              t={t}
            />
          )}
        />
      )
    }
    if (op.kind === 'snapshot') {
      return (
        <DoWriteFlow
          req={snapshotReq(item.id, op.name)}
          applyLabel={t('snapshot.apply')}
          onClose={close}
          diff={(p) => (
            <ActionDiff
              plan={p}
              label={`${t('snapshot.label')}: ${op.name}`}
              t={t}
            />
          )}
        />
      )
    }
    return (
      <DoWriteFlow
        req={tagsReq(item.id, op.tags)}
        applyLabel={t('tags.apply')}
        onClose={close}
        onWriteError={(e) => {
          if (isDoTagsError(e)) setTags(e.tags.join(', '))
        }}
        diff={(p) => <TagsDiff plan={p} t={t} />}
      />
    )
  })()

  const previewSnap = (e: FormEvent) => {
    e.preventDefault()
    if (snap.trim()) setOp({ kind: 'snapshot', name: snap.trim() })
  }
  const previewTags = (e: FormEvent) => {
    e.preventDefault()
    setOp({ kind: 'tags', tags: splitList(tags) })
  }

  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="sm:max-w-lg">
        <SheetHeader>
          <SheetTitle className="flex items-center gap-2">
            {item.name}
            <StatusChip status={item.status} />
          </SheetTitle>
          <SheetDescription>{t('droplet.description')}</SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">
          <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
            <dt className="text-muted-foreground">{t('col.region')}</dt>
            <dd>{item.region || '-'}</dd>
            <dt className="text-muted-foreground">{t('attr.size')}</dt>
            <dd className="font-mono">{item.size || '-'}</dd>
            {FACTS.filter((k) => attrs[k]).map((k) => (
              <div key={k} className="contents">
                <dt className="text-muted-foreground">{t(`attr.${k}`)}</dt>
                <dd className="font-mono break-all">{attrs[k]}</dd>
              </div>
            ))}
            <dt className="text-muted-foreground">{t('col.created')}</dt>
            <dd>
              {item.created_at ? <RelativeTime at={item.created_at} /> : '-'}
            </dd>
          </dl>
          <div
            role="group"
            aria-label={t('droplet.actions')}
            className="flex flex-wrap gap-2"
          >
            {VERBS.map(({ verb, destructive }) => (
              <Button
                key={verb}
                type="button"
                size="sm"
                variant={destructive ? 'destructive' : 'outline'}
                disabled={busy}
                onClick={() => setOp({ kind: 'action', verb })}
              >
                <VerbIcon verb={verb} />
                {t(`verb.${verb}`)}
              </Button>
            ))}
          </div>
          <form
            onSubmit={previewSnap}
            className="flex flex-wrap items-end gap-2"
          >
            <label className="grid min-w-40 flex-1 gap-1 text-xs text-muted-foreground">
              {t('snapshot.name')}
              <Input
                value={snap}
                disabled={busy}
                spellCheck={false}
                onChange={(e) => setSnap(e.target.value)}
                className="h-8 text-sm"
              />
            </label>
            <Button
              type="submit"
              size="sm"
              variant="outline"
              disabled={busy || !snap.trim()}
            >
              <CameraGlassIcon className="size-4" />
              {t('snapshot.preview')}
            </Button>
          </form>
          <form
            onSubmit={previewTags}
            className="flex flex-wrap items-end gap-2"
          >
            <label className="grid min-w-40 flex-1 gap-1 text-xs text-muted-foreground">
              {t('tags.label')}
              <Input
                value={tags}
                disabled={busy}
                spellCheck={false}
                placeholder={t('tags.placeholder')}
                onChange={(e) => setTags(e.target.value)}
                className="h-8 font-mono text-sm"
              />
            </label>
            <Button type="submit" size="sm" variant="outline" disabled={busy}>
              {t('tags.preview')}
            </Button>
          </form>
          {flow}
        </div>
      </SheetContent>
    </Sheet>
  )
}

// ref: 3463e4513397
