import { useState } from 'react'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { PresetCards, type PresetCard } from '../schedule/PresetCards'
import { RecommendFirstShell } from '../schedule/RecommendFirstShell'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import {
  composeValue,
  parseValue,
  RECORD_TYPES,
  ROUTING_POLICIES,
  validateRecord,
  type DnsValidationCode,
  type ValueParts,
} from '../../lib/dnsRecords'
import { useDnsHealthChecks, useSaveDnsRecord } from '../../queries/dns'
import type {
  DnsCapabilities,
  DnsIssue,
  DnsRecordSet,
  DnsRecordType,
  DnsRouting,
} from '../../types/dns'
import { RecordValueRows } from './RecordValueRows'
import { PasteToFill, type PasteFilled } from '../forms/PasteToFill'
import { usePasteT } from '../forms/usePasteT'
import { fitRecord, parseRecordText, type PastedRecord } from './recordPaste'

const COMMON_TYPES: DnsRecordType[] = ['A', 'CNAME', 'TXT', 'MX']
const MORE_ID = '__more__'
const ADVANCED_CODES: DnsValidationCode[] = [
  'ttl',
  'proxiedType',
  'setIdentifier',
  'routingWeight',
  'failoverRole',
]

function initialRows(r?: DnsRecordSet): ValueParts[] {
  if (!r || r.values.length === 0) return [{}]
  return r.values.map((v) => parseValue(r.type as DnsRecordType, v))
}

/** RecordDialog adds or edits one record set with per type fields, validated before the request. */
export function RecordDialog({
  zone,
  zoneName,
  caps,
  record,
  onClose,
}: {
  zone: string
  zoneName: string
  caps: DnsCapabilities
  record?: DnsRecordSet
  onClose: () => void
}) {
  const tx = useUntypedNamespaceT('dns')
  const tp = usePasteT()
  const save = useSaveDnsRecord(zone)
  const health = useDnsHealthChecks(caps.health_checks)
  const [name, setName] = useState(record?.name ?? '')
  const [type, setType] = useState<DnsRecordType>(
    (record?.type as DnsRecordType) ?? 'A',
  )
  const [rows, setRows] = useState<ValueParts[]>(initialRows(record))
  const [ttl, setTtl] = useState(
    String(record?.ttl ?? (caps.proxied ? 1 : 300)),
  )
  const [proxied, setProxied] = useState(record?.proxied ?? false)
  const [routing, setRouting] = useState<DnsRouting>(
    (record?.routing as DnsRouting) || 'simple',
  )
  const [setId, setSetId] = useState(record?.set_identifier ?? '')
  const [weight, setWeight] = useState(String(record?.weight ?? ''))
  const [failover, setFailover] = useState(record?.failover ?? '')
  const [healthId, setHealthId] = useState(record?.health_check_id ?? '')
  const [issues, setIssues] = useState<DnsIssue[]>([])
  const [touched, setTouched] = useState(false)
  const [showMore, setShowMore] = useState(false)
  // Open Advanced up front when editing a record that already uses those options.
  const [advancedOpen, setAdvancedOpen] = useState(
    !!record && (!!record.proxied || (record.routing ?? 'simple') !== 'simple'),
  )
  const otherTypes = RECORD_TYPES.filter((rt) => !COMMON_TYPES.includes(rt))
  const moreSelected = showMore || !COMMON_TYPES.includes(type)
  const typeCards: PresetCard[] = [
    ...COMMON_TYPES.map((rt) => ({
      id: rt,
      label: rt,
      caption: tx(`record.typeCaption.${rt}`),
    })),
    {
      id: MORE_ID,
      label: tx('record.moreTypes'),
      caption: tx('record.moreTypesCaption'),
    },
  ]

  function pickType(v: DnsRecordType) {
    setType(v)
    setRows([v === 'CAA' ? { flags: '0', tag: 'issue' } : {}])
  }

  const parsePaste = (text: string) => {
    const parsed = parseRecordText(text, zoneName)
    return parsed && fitRecord(parsed, caps).record ? parsed : null
  }
  const explainPaste = (text: string) => {
    const parsed = parseRecordText(text, zoneName)
    const refused = parsed ? fitRecord(parsed, caps).refused : null
    return refused ? tp(`dns.refused.${refused}`) : null
  }

  function fillFromPaste(parsed: PastedRecord): PasteFilled {
    const before = { name, type, rows, ttl, showMore }
    const { record: fit, refused } = fitRecord(parsed, caps)
    const next = fit ?? parsed
    setType(next.type)
    setRows([parseValue(next.type, next.value)])
    setShowMore(!COMMON_TYPES.includes(next.type))
    if (next.name !== null) setName(next.name)
    if (next.ttl !== null) setTtl(String(next.ttl))
    const filled = [
      'type',
      next.name !== null && 'name',
      next.ttl !== null && 'ttl',
      'values',
    ].filter((f): f is string => Boolean(f))
    return {
      what: tp('dns.what', { type: next.type }),
      fields: filled.map((f) => tp(`field.${f}`)),
      note: refused ? tp(`dns.refused.${refused}`) : undefined,
      undo: () => {
        setName(before.name)
        setType(before.type)
        setRows(before.rows)
        setTtl(before.ttl)
        setShowMore(before.showMore)
      },
    }
  }

  const draft: DnsRecordSet = {
    name: name.trim() || '@',
    type,
    ttl: Number(ttl) || 0,
    values: rows.map((r) => composeValue(type, r)),
    proxied: caps.proxied && proxied,
    routing,
    set_identifier: routing === 'simple' ? undefined : setId.trim(),
    weight:
      routing === 'weighted' && weight !== '' ? Number(weight) : undefined,
    failover: routing === 'failover' ? failover : undefined,
    health_check_id: healthId || undefined,
  }
  const problems = validateRecord(draft, caps)
  const proxiable = caps.proxied && ['A', 'AAAA', 'CNAME'].includes(type)

  function submit() {
    setTouched(true)
    if (problems.length > 0) {
      // Errors on TTL, proxy or routing live under Advanced, so show them.
      if (problems.some((p) => ADVANCED_CODES.includes(p))) {
        setAdvancedOpen(true)
      }
      return
    }
    save.mutate(
      {
        record: draft,
        original: record
          ? {
              name: record.name,
              type: record.type,
              set_identifier: record.set_identifier,
            }
          : undefined,
      },
      {
        onSuccess: (res) => {
          for (const w of res.issues ?? []) {
            toast.add({
              title: tx('record.warning'),
              description: w.message,
              type: 'warning',
            })
          }
          toast.add({
            title: tx('record.savedToast', { name: res.record.name }),
            type: 'success',
          })
          onClose()
        },
        onError: (err) => {
          setIssues(err.issues)
          if (err.issues.length === 0) {
            toast.add({
              title: tx('record.failedToast'),
              description: err.message,
              type: 'error',
            })
          }
        },
      },
    )
  }

  return (
    <ModalShell
      open={true}
      onOpenChange={(o) => (o ? undefined : onClose())}
      size="md"
      title={record ? tx('record.editTitle') : tx('record.addTitle')}
      subtitle={tx('record.lead', { zone: zoneName })}
      focusBody
    >
      <div className="grid gap-4">
        {record ? null : (
          <PasteToFill
            label={tp('dns.label')}
            accepts={tp('dns.accepts')}
            placeholder="www 300 IN CNAME target.example.net."
            parse={parsePaste}
            explain={explainPaste}
            fill={fillFromPaste}
          />
        )}
        <RecommendFirstShell
          bare
          label={tx('record.type')}
          advancedOpen={advancedOpen}
          onAdvancedChange={setAdvancedOpen}
          advancedLabel={tx('record.advanced')}
          onSubmit={submit}
          recommended={
            <>
              {record ? (
                <div className="space-y-1.5">
                  <Label htmlFor="dns-record-type">{tx('record.type')}</Label>
                  <Select value={type}>
                    <SelectTrigger
                      id="dns-record-type"
                      className="w-full sm:w-40"
                      disabled
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {RECORD_TYPES.map((rt) => (
                        <SelectItem key={rt} value={rt}>
                          {rt}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              ) : (
                <div className="min-w-0 space-y-2">
                  <PresetCards
                    ariaLabel={tx('record.type')}
                    className="grid-cols-2 sm:grid-cols-5 lg:grid-cols-5"
                    value={moreSelected ? MORE_ID : type}
                    cards={typeCards}
                    onChange={(id) => {
                      if (id === MORE_ID) {
                        setShowMore(true)
                        if (COMMON_TYPES.includes(type)) {
                          pickType(otherTypes[0] ?? 'AAAA')
                        }
                        return
                      }
                      setShowMore(false)
                      pickType(id as DnsRecordType)
                    }}
                  />
                  {moreSelected ? (
                    <Select
                      value={type}
                      onValueChange={(v) => pickType(v as DnsRecordType)}
                    >
                      <SelectTrigger
                        id="dns-record-type"
                        aria-label={tx('record.otherType')}
                        className="w-full sm:w-40"
                      >
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {otherTypes.map((rt) => (
                          <SelectItem key={rt} value={rt}>
                            {rt}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  ) : null}
                </div>
              )}
              <div className="space-y-1.5">
                <Label htmlFor="dns-record-name">{tx('record.name')}</Label>
                <Input
                  id="dns-record-name"
                  value={name}
                  placeholder="@"
                  className="font-mono"
                  onChange={(e) => setName(e.target.value)}
                />
                <p className="text-xs text-muted-foreground">
                  {tx('record.nameHint', { zone: zoneName })}
                </p>
              </div>
              <div className="space-y-1.5">
                <Label>{tx('record.values')}</Label>
                <RecordValueRows type={type} rows={rows} onChange={setRows} />
              </div>
              {touched && problems.length > 0 ? (
                <ul
                  className="space-y-0.5 text-sm text-destructive"
                  role="alert"
                >
                  {problems.map((p) => (
                    <li key={p}>{tx(`validation.${p}`)}</li>
                  ))}
                </ul>
              ) : null}
              {issues.length > 0 ? (
                <ul
                  className="space-y-0.5 text-sm text-destructive"
                  role="alert"
                >
                  {issues.map((is) => (
                    <li key={is.code}>{is.message}</li>
                  ))}
                </ul>
              ) : null}
            </>
          }
          advanced={
            <div className="space-y-3">
              <div className="grid items-end gap-3 sm:grid-cols-[6rem_1fr]">
                <div className="space-y-1.5">
                  <Label htmlFor="dns-record-ttl">{tx('record.ttl')}</Label>
                  <Input
                    id="dns-record-ttl"
                    inputMode="numeric"
                    value={ttl}
                    onChange={(e) => setTtl(e.target.value)}
                  />
                </div>
                {proxiable ? (
                  <div className="flex items-center gap-2 pb-2">
                    <Switch
                      id="dns-record-proxied"
                      checked={proxied}
                      onCheckedChange={setProxied}
                    />
                    <Label htmlFor="dns-record-proxied">
                      {tx('record.proxied')}
                    </Label>
                  </div>
                ) : null}
              </div>
              {caps.proxied ? (
                <p className="text-xs text-muted-foreground">
                  {tx('record.ttlAutoHint')}
                </p>
              ) : null}
              {caps.routing ? (
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor="dns-record-routing">
                      {tx('record.routing')}
                    </Label>
                    <Select
                      value={routing}
                      onValueChange={(v) => setRouting(v as DnsRouting)}
                    >
                      <SelectTrigger id="dns-record-routing" className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {ROUTING_POLICIES.map((p) => (
                          <SelectItem key={p} value={p}>
                            {tx(`record.routingPolicy.${p}`)}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  {routing !== 'simple' ? (
                    <div className="space-y-1.5">
                      <Label htmlFor="dns-record-setid">
                        {tx('record.setIdentifier')}
                      </Label>
                      <Input
                        id="dns-record-setid"
                        value={setId}
                        onChange={(e) => setSetId(e.target.value)}
                      />
                    </div>
                  ) : null}
                  {routing === 'weighted' ? (
                    <div className="space-y-1.5">
                      <Label htmlFor="dns-record-weight">
                        {tx('record.weight')}
                      </Label>
                      <Input
                        id="dns-record-weight"
                        inputMode="numeric"
                        value={weight}
                        onChange={(e) => setWeight(e.target.value)}
                      />
                    </div>
                  ) : null}
                  {routing === 'failover' ? (
                    <div className="space-y-1.5">
                      <Label htmlFor="dns-record-failover">
                        {tx('record.failover')}
                      </Label>
                      <Select
                        value={failover}
                        onValueChange={(v) =>
                          setFailover(String(v) as 'PRIMARY' | 'SECONDARY')
                        }
                      >
                        <SelectTrigger
                          id="dns-record-failover"
                          className="w-full"
                        >
                          <SelectValue
                            placeholder={tx('record.failoverPick')}
                          />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="PRIMARY">
                            {tx('record.primary')}
                          </SelectItem>
                          <SelectItem value="SECONDARY">
                            {tx('record.secondary')}
                          </SelectItem>
                        </SelectContent>
                      </Select>
                    </div>
                  ) : null}
                  {routing !== 'simple' && caps.health_checks ? (
                    <div className="space-y-1.5">
                      <Label htmlFor="dns-record-health">
                        {tx('record.healthCheck')}
                      </Label>
                      <Select
                        value={healthId}
                        onValueChange={(v) => setHealthId(String(v ?? ''))}
                      >
                        <SelectTrigger
                          id="dns-record-health"
                          className="w-full"
                        >
                          <SelectValue
                            placeholder={tx('record.noHealthCheck')}
                          />
                        </SelectTrigger>
                        <SelectContent>
                          {(health.data ?? []).map((h) => (
                            <SelectItem key={h.id} value={h.id ?? ''}>
                              {h.type} {h.fqdn ?? h.ip_address}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                  ) : null}
                </div>
              ) : null}
            </div>
          }
          footer={
            <>
              <Button variant="outline" onClick={onClose}>
                {tx('common.cancel')}
              </Button>
              <Button disabled={save.isPending} onClick={submit}>
                {save.isPending ? tx('record.saving') : tx('record.save')}
              </Button>
            </>
          }
        />
      </div>
    </ModalShell>
  )
}
