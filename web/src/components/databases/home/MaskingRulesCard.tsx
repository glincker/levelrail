import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import { useDatabaseBranches } from '../../../queries/databaseBranches'
import {
  MASK_TRANSFORMS,
  useDatabaseMasking,
  useSetDatabaseMasking,
  type DatabaseMasking,
  type MaskTransform,
} from '../../../queries/databaseMasking'
import { useDatabaseFullSchema } from '../../../queries/databaseViewer'
import type { DbSchemaNode } from '../../../types/databaseViewer'
import {
  DEFAULT_SCHEMA,
  draftProblem,
  sameRules,
  toDraft,
  toWire,
  weakens,
  type DraftRule,
} from './maskingDraft'

function Suggestions({ id, values }: { id: string; values: string[] }) {
  return (
    <datalist id={id}>
      {values.map((v) => (
        <option key={v} value={v} />
      ))}
    </datalist>
  )
}

function RuleRow({
  rule,
  index,
  schemas,
  onChange,
  onRemove,
}: {
  rule: DraftRule
  index: number
  schemas: DbSchemaNode[]
  onChange: (patch: Partial<DraftRule>) => void
  onRemove: () => void
}) {
  const { t } = useTranslation('dbBranches')
  const listId = useId()
  const n = index + 1
  const tables =
    schemas.find((s) => s.name === (rule.schema || DEFAULT_SCHEMA))?.tables ??
    []
  const columns = tables.find((x) => x.name === rule.table)?.columns ?? []

  return (
    <li className="flex flex-wrap items-center gap-2">
      <Input
        aria-label={t('masking.schemaAria', { n })}
        className="w-28"
        placeholder={DEFAULT_SCHEMA}
        list={`${listId}-s`}
        autoComplete="off"
        value={rule.schema}
        onChange={(e) => onChange({ schema: e.target.value })}
      />
      <Input
        aria-label={t('masking.tableAria', { n })}
        className="w-40"
        placeholder={t('masking.table')}
        list={`${listId}-t`}
        autoComplete="off"
        value={rule.table}
        onChange={(e) => onChange({ table: e.target.value })}
      />
      <Input
        aria-label={t('masking.columnAria', { n })}
        className="w-40"
        placeholder={t('masking.column')}
        list={`${listId}-c`}
        autoComplete="off"
        value={rule.column}
        onChange={(e) => onChange({ column: e.target.value })}
      />
      <NativeSelect
        aria-label={t('masking.transformAria', { n })}
        className="w-fit"
        value={rule.transform}
        onChange={(e) =>
          onChange({ transform: e.target.value as MaskTransform })
        }
      >
        {MASK_TRANSFORMS.map((x) => (
          <option key={x} value={x}>
            {t(`masking.transform.${x}`)}
          </option>
        ))}
      </NativeSelect>
      {rule.transform === 'fixed' ? (
        <Input
          aria-label={t('masking.valueAria', { n })}
          className="w-40"
          placeholder={t('masking.value')}
          autoComplete="off"
          value={rule.value}
          onChange={(e) => onChange({ value: e.target.value })}
        />
      ) : null}
      <Button
        type="button"
        size="sm"
        variant="ghost"
        aria-label={t('masking.removeAria', { n })}
        onClick={onRemove}
      >
        {t('masking.remove')}
      </Button>
      <Suggestions id={`${listId}-s`} values={schemas.map((s) => s.name)} />
      <Suggestions id={`${listId}-t`} values={tables.map((x) => x.name)} />
      <Suggestions id={`${listId}-c`} values={columns.map((c) => c.name)} />
    </li>
  )
}

function RulesEditor({
  name,
  masking,
}: {
  name: string
  masking: DatabaseMasking
}) {
  const { t } = useTranslation('dbBranches')
  const save = useSetDatabaseMasking(name)
  const [draft, setDraft] = useState<DraftRule[] | null>(null)
  const [touched, setTouched] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const schema = useDatabaseFullSchema(name, touched)
  const saved = masking.rules
  const rows = draft ?? toDraft(saved)
  const next = toWire(rows)
  const problem = draftProblem(next)
  const dirty = draft !== null && !sameRules(toWire(toDraft(saved)), next)

  function add() {
    setTouched(true)
    const id = rows.reduce((max, r) => Math.max(max, r.id), -1) + 1
    setDraft([
      ...rows,
      {
        id,
        schema: DEFAULT_SCHEMA,
        table: '',
        column: '',
        transform: 'hash',
        value: '',
      },
    ])
  }

  function commit() {
    save.mutate(next, {
      onSuccess: () => {
        setDraft(null)
        setConfirming(false)
        toast.add({ title: t('masking.saved'), type: 'success' })
      },
    })
  }

  return (
    <form
      className="space-y-3"
      onFocus={() => setTouched(true)}
      onSubmit={(e) => {
        e.preventDefault()
        if (weakens(toWire(toDraft(saved)), next)) setConfirming(true)
        else commit()
      }}
    >
      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('masking.empty')}</p>
      ) : (
        <ul className="space-y-2">
          {rows.map((r, i) => (
            <RuleRow
              key={r.id}
              rule={r}
              index={i}
              schemas={schema.data?.schemas ?? []}
              onChange={(patch) =>
                setDraft(
                  rows.map((x) => (x.id === r.id ? { ...x, ...patch } : x)),
                )
              }
              onRemove={() => setDraft(rows.filter((x) => x.id !== r.id))}
            />
          ))}
        </ul>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" size="sm" variant="outline" onClick={add}>
          {t('masking.add')}
        </Button>
        <Button
          type="submit"
          size="sm"
          disabled={!dirty || problem !== null || save.isPending}
        >
          {t('masking.save')}
        </Button>
        {draft !== null ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => {
              setDraft(null)
              save.reset()
            }}
          >
            {t('masking.discard')}
          </Button>
        ) : null}
        {dirty && problem ? (
          <span role="status" className="text-xs text-muted-foreground">
            {t(`masking.${problem}`)}
          </span>
        ) : null}
      </div>
      {save.error && !confirming ? (
        <Alert variant="destructive">
          <AlertDescription>{save.error.message}</AlertDescription>
        </Alert>
      ) : null}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('masking.confirmTitle')}
        description={t('masking.confirmBody')}
        confirmLabel={t('masking.save')}
        tone="destructive"
        pending={save.isPending}
        error={save.error?.message}
        onConfirm={commit}
      />
    </form>
  )
}

/** MaskingRulesCard edits which columns are rewritten in anonymized branches. */
export function MaskingRulesCard({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('dbBranches')
  const { data, isLoading, error } = useDatabaseMasking(name)
  const root = useDatabaseBranches(name).data?.root
  const onBranch = !!root && root !== name

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2">
          {t('masking.title')}
          {data?.supported && !onBranch ? (
            <Badge variant={data.rules.length > 0 ? 'success' : 'muted'}>
              {t('masking.count', { count: data.rules.length })}
            </Badge>
          ) : null}
        </CardTitle>
        <CardDescription>
          {t('masking.description')}
          {data?.updated_at
            ? ` ${t('masking.updated', {
                version: data.version,
                date: formatDateTime(new Date(data.updated_at)),
              })}`
            : ''}
        </CardDescription>
      </CardHeader>
      <CardContent>
        {isLoading ? (
          <Skeleton className="h-16 w-full" />
        ) : error || !data ? (
          <Alert variant="destructive">
            <AlertDescription>
              {t('masking.loadFailed', { error: error?.message ?? '' })}
            </AlertDescription>
          </Alert>
        ) : onBranch ? (
          <p className="text-sm text-muted-foreground">
            {t('masking.onBranch', { root })}
          </p>
        ) : !data.supported ? (
          <p className="text-sm text-muted-foreground">
            {t('masking.unsupported', { engine: data.engine })}
          </p>
        ) : (
          <RulesEditor key={name} name={name} masking={data} />
        )}
      </CardContent>
    </Card>
  )
}

// ref: a9c0ed3990dc
