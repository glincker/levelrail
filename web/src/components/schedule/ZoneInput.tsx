import { useId, useState, type ComponentProps } from 'react'
import { Input } from '@/components/ui/input'
import { supportedTimezones } from '@/lib/userPreferences'

/** ZoneInput is a time zone field that offers the IANA list and still accepts typing. */
export function ZoneInput(props: ComponentProps<typeof Input>) {
  const listId = useId()
  const [zones] = useState(() => ['UTC', ...supportedTimezones()])
  return (
    <>
      <Input {...props} list={listId} />
      <datalist id={listId}>
        {zones.map((zone) => (
          <option key={zone} value={zone} />
        ))}
      </datalist>
    </>
  )
}

// ref: 34a52333fe0c
