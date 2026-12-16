import { useMemo, useState } from 'react'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { SearchSelect } from '@/components/ui/search-select'

/** TimezoneChip shows the zone as a chip; clicking opens a searchable list of IANA zones. */
export function TimezoneChip({
  value,
  onChange,
  ariaLabel,
  searchPlaceholder,
  emptyMessage,
}: {
  value: string
  onChange: (zone: string) => void
  ariaLabel: string
  searchPlaceholder: string
  emptyMessage: string
}) {
  const [zones] = useState(() => ['UTC', ...Intl.supportedValuesOf('timeZone')])
  const options = useMemo(
    () => zones.map((zone) => ({ value: zone, label: zone })),
    [zones],
  )
  return (
    <SearchSelect
      options={options}
      value={value}
      onValueChange={onChange}
      ariaLabel={ariaLabel}
      searchPlaceholder={searchPlaceholder}
      emptyMessage={emptyMessage}
      icon={<GlobeGlassIcon aria-hidden="true" className="size-4" />}
      className="h-8 w-56"
    />
  )
}

// ref: adbcfdf8e6f5
