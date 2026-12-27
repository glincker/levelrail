import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { matchesText } from '@/lib/textMatch'
import { appKeys, fetchApps } from '../queries/apps'
import { useNodeListOptional } from '../queries/nodes'

const FILTER_FROM = 7

interface PickerProps {
  id: string
  label: string
  value: string[]
  onChange: (value: string[]) => void
}

interface ChecklistProps extends PickerProps {
  options: string[]
  // Other spellings the server matches, such as a node id.
  aliases?: string[]
  labelFor?: (value: string) => string
  loading?: boolean
  failed?: boolean
}

// Typing stays possible when the list cannot load, so the form is never stuck.
function TypedNames({ id, label, value, onChange }: PickerProps) {
  const { t: tm } = useTranslation('maintenance')
  const [raw, setRaw] = useState(value.join(', '))
  return (
    <div className="space-y-1.5">
      <label htmlFor={id} className="text-sm font-medium">
        {label}
      </label>
      <Input
        id={id}
        value={raw}
        onChange={(e) => {
          setRaw(e.target.value)
          onChange(
            e.target.value
              .split(',')
              .map((s) => s.trim())
              .filter(Boolean),
          )
        }}
      />
      <p className="text-xs text-muted-foreground">{tm('picker.loadFailed')}</p>
    </div>
  )
}

export function NameChecklist({
  options,
  aliases = [],
  labelFor,
  loading,
  failed,
  ...props
}: ChecklistProps) {
  const { t: tm } = useTranslation('maintenance')
  const [filter, setFilter] = useState('')
  const { id, label, value, onChange } = props
  if (failed) return <TypedNames {...props} />

  // The server compares names without case.
  const known = new Set(
    [...options, ...aliases].map((name) => name.toLowerCase()),
  )
  const missing = loading
    ? []
    : value.filter((name) => !known.has(name.toLowerCase()))
  const picked = new Set(value.map((name) => name.toLowerCase()))
  const extra = value.filter(
    (name) => !options.some((o) => o.toLowerCase() === name.toLowerCase()),
  )
  const rows = [...extra, ...options].filter((name) =>
    matchesText(filter, labelFor?.(name) ?? name),
  )

  function toggle(name: string, checked: boolean) {
    const rest = value.filter((v) => v.toLowerCase() !== name.toLowerCase())
    onChange(checked ? [...rest, name] : rest)
  }

  let empty = ''
  if (loading) empty = tm('picker.loading')
  else if (options.length === 0 && extra.length === 0) empty = tm('picker.none')
  else if (rows.length === 0) empty = tm('picker.noMatch')

  return (
    <fieldset id={id} className="space-y-1.5">
      <legend className="mb-1 text-sm font-medium">{label}</legend>
      {options.length >= FILTER_FROM ? (
        <Input
          value={filter}
          aria-label={tm('picker.filter', { label })}
          placeholder={tm('picker.filter', { label })}
          onChange={(e) => {
            setFilter(e.target.value)
          }}
          onKeyDown={(e) => {
            if (e.key === 'Enter') e.preventDefault()
          }}
        />
      ) : null}
      {empty ? <p className="text-sm text-muted-foreground">{empty}</p> : null}
      {rows.length > 0 ? (
        <div className="flex max-h-32 flex-col gap-1.5 overflow-y-auto">
          {rows.map((name) => (
            <label key={name} className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={picked.has(name.toLowerCase())}
                onCheckedChange={(checked) => {
                  toggle(name, checked === true)
                }}
              />
              <span className="min-w-0 break-all">
                {labelFor?.(name) ?? name}
              </span>
              {missing.includes(name) ? (
                <span className="text-xs text-destructive">
                  {tm('picker.missing')}
                </span>
              ) : null}
            </label>
          ))}
        </div>
      ) : null}
    </fieldset>
  )
}

export function AppNameChecklist(props: PickerProps) {
  // Unscoped: a saved name from another project is not missing.
  const apps = useQuery({
    queryKey: appKeys.list('', ''),
    queryFn: () => fetchApps(),
    retry: false,
  })
  return (
    <NameChecklist
      {...props}
      options={(apps.data ?? []).map((a) => a.name)}
      loading={apps.isPending}
      failed={apps.isError}
    />
  )
}

export function NodeNameChecklist(props: PickerProps) {
  const nodes = useNodeListOptional()
  return (
    <NameChecklist
      {...props}
      options={(nodes.data ?? []).map((n) => n.name)}
      aliases={(nodes.data ?? []).map((n) => n.id)}
      loading={nodes.isPending}
      failed={nodes.isError}
    />
  )
}

// ref: 0fd955de0ab4
