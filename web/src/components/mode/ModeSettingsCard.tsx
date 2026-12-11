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
import { Button } from '@/components/ui/button'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useStoredRaw, writeRaw } from '@/lib/usage/localStore'
import { useUiMode } from '@/hooks/useUiMode'
import { modeSuggestionQueryOptions } from '@/queries/modeSuggestion'
import { ModePicker } from './ModePicker'
import { PackSuggestion } from './PackSuggestion'

const LEGACY_DISMISSED_KEY = 'shell.mode.legacyDismissed'

/** ModeSettingsCard changes the mode any time, with the same diff view as first run. */
export function ModeSettingsCard() {
  const { t } = useTranslation('dashboard')
  const { mode, legacy } = useUiMode()
  const asked = useStoredRaw(LEGACY_DISMISSED_KEY) !== null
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
        {legacy && !asked ? (
          <div
            role="note"
            className="mb-3 flex flex-wrap items-center gap-2 rounded-lg border border-border bg-muted px-3 py-2 text-sm"
          >
            <span className="min-w-0 flex-1">{t('mode.pickPrompt')}</span>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => {
                writeRaw(LEGACY_DISMISSED_KEY, '1')
              }}
            >
              {t('mode.skip')}
            </Button>
          </div>
        ) : null}
        <ModePicker
          key={key}
          current={mode}
          detected={detected}
          onDone={() => {
            setKey((k) => k + 1)
          }}
        />
        {mode ? <PackSuggestion mode={mode} /> : null}
      </CardContent>
    </Card>
  )
}
