import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CirclePlusGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { toast } from '@/components/ui/toast'
import { lanServiceUrl } from '@/components/cloudflareTunnel/connectorCommands'
import { CfApiError } from '../../../queries/cloudflareApi'
import type { DnsFocus } from '../tabRegistry'
import { hubStepUpMessage, useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  isDnsConflictError,
  useSaveHostnames,
  type HostnameInput,
  type HostnamesPlan,
  type Tunnel,
} from '../../../queries/cloudflareTunnels'

const DEFAULT_SERVICE = 'http://localhost:8080'
const PRESETS = [
  'http://localhost:8080',
  'http://localhost:3000',
  'http://localhost:80',
  'https://localhost:443',
  'http://host.docker.internal:8080',
] as const
const CUSTOM = 'custom'

interface Row extends HostnameInput {
  key: number
}

let rowSeq = 0
const mkRow = (r: HostnameInput): Row => ({ ...r, key: rowSeq++ })

export function HostnamesSheet({
  tunnel,
  zoneName,
  onOpenDns,
  onClose,
}: Readonly<{
  tunnel: Tunnel
  zoneName: string
  onOpenDns: (focus?: DnsFocus) => void
  onClose: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const save = useSaveHostnames()
  const lan = lanServiceUrl()
  const presets: readonly string[] = lan ? [lan, ...PRESETS] : PRESETS
  const [rows, setRows] = useState<Row[]>(() =>
    tunnel.hostnames.length > 0
      ? tunnel.hostnames.map((h) =>
          mkRow({ hostname: h.hostname, service: h.service, path: h.path }),
        )
      : [
          mkRow({
            hostname: zoneName ? `app.${zoneName}` : '',
            service: DEFAULT_SERVICE,
          }),
        ],
  )
  const [autoCname, setAutoCname] = useState(true)
  const [plan, setPlan] = useState<HostnamesPlan | null>(null)
  const [error, setError] = useState('')
  const [conflict, setConflict] = useState<CfApiError | null>(null)
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(hubStepUpMessage(e, t)),
  )
  const edit = (key: number, patch: Partial<HostnameInput>) => {
    setRows((rs) => rs.map((r) => (r.key === key ? { ...r, ...patch } : r)))
    setPlan(null)
  }
  const payload = () =>
    rows
      .filter((r) => r.hostname.trim() !== '')
      .map(({ hostname, service, path }) => ({
        hostname: hostname.trim(),
        service: service.trim(),
        ...(path ? { path } : {}),
      }))
  const fail = (err: unknown) => {
    if (isDnsConflictError(err) && err instanceof CfApiError) setConflict(err)
    setError(hubStepUpMessage(err, t))
  }
  const preview = () => {
    setError('')
    setConflict(null)
    save.mutate(
      {
        id: tunnel.id,
        hostnames: payload(),
        auto_cname: autoCname,
        dry_run: true,
      },
      { onSuccess: (r) => setPlan(r as HostnamesPlan), onError: fail },
    )
  }
  const apply = () => {
    setError('')
    setConflict(null)
    void stepUp.run(async () => {
      try {
        await save.mutateAsync({
          id: tunnel.id,
          hostnames: payload(),
          auto_cname: autoCname,
          dry_run: false,
        })
      } catch (err) {
        if (isDnsConflictError(err)) {
          fail(err)
          return
        }
        throw err
      }
      toast.add({ type: 'success', title: t('tunnels.hostnamesSaved') })
      onClose()
    }, plan?.step_up?.reason)
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-xl">
        <SheetHeader>
          <SheetTitle>{t('tunnels.hostnamesTitle')}</SheetTitle>
          <SheetDescription>{tunnel.name}</SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">
          <p className="text-xs text-muted-foreground">
            {t('tunnels.serviceHint', {
              url: lan ?? 'http://host.docker.internal:8080',
            })}
          </p>
          <ul className="grid gap-2">
            {rows.map((r, i) => (
              <li
                key={r.key}
                className="grid grid-cols-[1fr_auto] gap-2 sm:grid-cols-[1fr_1fr_auto_auto]"
              >
                <Input
                  aria-label={t('tunnels.hostname', { n: i + 1 })}
                  value={r.hostname}
                  onChange={(e) => edit(r.key, { hostname: e.target.value })}
                  className="font-mono"
                  autoComplete="off"
                  spellCheck={false}
                />
                <Input
                  aria-label={t('tunnels.service', { n: i + 1 })}
                  value={r.service}
                  onChange={(e) => edit(r.key, { service: e.target.value })}
                  className="font-mono"
                  autoComplete="off"
                  spellCheck={false}
                />
                <NativeSelect
                  aria-label={t('tunnels.preset', { n: i + 1 })}
                  value={presets.includes(r.service) ? r.service : CUSTOM}
                  onChange={(e) =>
                    e.target.value !== CUSTOM &&
                    edit(r.key, { service: e.target.value })
                  }
                >
                  <option value={CUSTOM}>{t('tunnels.custom')}</option>
                  {presets.map((p) => (
                    <option key={p} value={p}>
                      {p}
                    </option>
                  ))}
                </NativeSelect>
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  aria-label={t('tunnels.removeRow', { n: i + 1 })}
                  onClick={() => {
                    setRows((rs) => rs.filter((x) => x.key !== r.key))
                    setPlan(null)
                  }}
                >
                  <XGlassIcon />
                </Button>
              </li>
            ))}
          </ul>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                setRows((rs) => [
                  ...rs,
                  mkRow({
                    hostname: zoneName ? `.${zoneName}` : '',
                    service: DEFAULT_SERVICE,
                  }),
                ])
                setPlan(null)
              }}
            >
              <CirclePlusGlassIcon />
              {t('tunnels.addHostname')}
            </Button>
            <label className="flex items-center gap-2 text-sm">
              <Switch
                checked={autoCname}
                onCheckedChange={(v) => {
                  setAutoCname(v)
                  setPlan(null)
                }}
              />
              {t('tunnels.autoCname')}
            </label>
          </div>
          {plan ? (
            <section className="grid gap-1" aria-live="polite">
              {plan.diff.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  {t('dnsEd.noChanges')}
                </p>
              ) : (
                <ul className="grid gap-0.5 font-mono text-xs">
                  {plan.diff.map((d) => (
                    <li
                      key={`${d.op}-${d.hostname}`}
                      className="flex items-center gap-2 rounded-md bg-muted/60 px-2 py-1"
                    >
                      <Badge
                        variant={
                          d.op === 'add'
                            ? 'success'
                            : d.op === 'update'
                              ? 'info'
                              : 'destructive'
                        }
                      >
                        {t(`tunnels.op.${d.op}`)}
                      </Badge>
                      <span className="min-w-0 break-all">
                        {d.hostname} {d.service}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          ) : null}
          {plan?.critical ? (
            <p className="text-sm text-muted-foreground">
              {t('tunnels.criticalNote')}
            </p>
          ) : null}
          {error ? (
            <div role="alert" className="grid gap-1 text-sm text-destructive">
              <p>{error}</p>
              {conflict ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="w-fit"
                  onClick={() =>
                    onOpenDns({
                      zone: tunnel.hostnames.find(
                        (h) => h.hostname === conflict.hostname,
                      )?.zone_id,
                      record: conflict.recordId,
                    })
                  }
                >
                  {t('tunnels.openDnsRecord', {
                    hostname: conflict.hostname ?? '',
                  })}
                </Button>
              ) : null}
            </div>
          ) : null}
        </div>
        <SheetFooter className="flex-row justify-end">
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="button"
            variant="outline"
            disabled={save.isPending}
            onClick={preview}
          >
            {t('dnsEd.preview')}
          </Button>
          <Button
            type="button"
            disabled={!plan || save.isPending}
            onClick={apply}
          >
            {t('tunnels.apply')}
          </Button>
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: d78860278b49
