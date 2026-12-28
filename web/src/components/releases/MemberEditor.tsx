import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'

import type { MemberChoice } from './types'

export function MemberEditor({
  app,
  choice,
  onChange,
}: Readonly<{
  app: string
  choice: MemberChoice
  onChange: (next: MemberChoice) => void
}>) {
  const t = useUntypedNamespaceT('releaseGroups')
  return (
    <fieldset className="space-y-1">
      <legend className="font-medium">{app}</legend>
      <div className="flex gap-2">
        <Select
          value={choice.source}
          onValueChange={(source) => {
            onChange({ ...choice, source: source as MemberChoice['source'] })
          }}
        >
          <SelectTrigger className="w-32" aria-label={t('source', { app })}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="image">{t('sourceImage')}</SelectItem>
            <SelectItem value="ref">{t('sourceRef')}</SelectItem>
          </SelectContent>
        </Select>
        <Input
          aria-label={t(choice.source === 'ref' ? 'ref' : 'image', { app })}
          placeholder={t('skip')}
          value={choice.value}
          onChange={(e) => {
            onChange({ ...choice, value: e.target.value })
          }}
        />
      </div>
    </fieldset>
  )
}

// ref: c5e7bd122c9e
