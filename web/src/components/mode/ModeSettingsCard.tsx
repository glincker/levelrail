import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useUiMode } from '@/hooks/useUiMode'
import { modeSuggestionQueryOptions } from '@/queries/modeSuggestion'
import { ModePicker } from './ModePicker'

/** ModeSettingsCard changes the mode any time, with the same diff view as first run. */
export function ModeSettingsCard() {
  const { t } = useTranslation('dashboard')
  const { mode } = useUiMode()
  const [key, setKey] = useState(0)
  const isRoot = useIsRoot()
  const detected = useQuery(modeSuggestionQueryOptions(isRoot)).data?.mode
  return (
    <Card size="sm">
      <CardHeader>
        <CardTitle>{t('mode.title')}</CardTitle>
        <CardDescription>
          {mode
            ? t('mode.current', { mode: t(`mode.modes.${mode}.name`) })
            : t('mode.none')}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <ModePicker
          key={key}
          current={mode}
          detected={detected}
          onDone={() => {
            setKey((k) => k + 1)
          }}
        />
      </CardContent>
    </Card>
  )
}
