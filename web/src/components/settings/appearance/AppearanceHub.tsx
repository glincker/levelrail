import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { RotateCcwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { useTheme } from '@/components/ThemeProvider'
import { AppearancePreview } from './AppearancePreview'
import { ThemeCards } from './ThemeCards'

/** AppearanceHub is the top of the page: the main choices beside a live preview. */
export function AppearanceHub({
  onReset,
  quickSlot,
}: {
  onReset: () => void
  /** Accent and density controls, shown under the theme cards. */
  quickSlot?: ReactNode
}) {
  const { t } = useTranslation('settings')
  const { theme, setTheme } = useTheme()
  const [notice, setNotice] = useState<'saved' | 'resetDone' | null>(null)

  return (
    <div className="grid min-w-0 gap-4 xl:grid-cols-2">
      <Card>
        <CardHeader>
          <CardTitle>{t('appearancePage.hub.theme.title')}</CardTitle>
        </CardHeader>
        <CardContent className="@container/themes flex flex-col gap-4">
          <ThemeCards
            label={t('appearancePage.hub.theme.title')}
            value={theme}
            onChange={(next) => {
              setTheme(next)
              setNotice('saved')
            }}
          />
          {quickSlot}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p
              role="status"
              aria-live="polite"
              className="text-xs text-muted-foreground"
            >
              {notice
                ? t(`appearancePage.hub.${notice}`)
                : t('appearancePage.savedHere')}
            </p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                onReset()
                setNotice('resetDone')
              }}
            >
              <RotateCcwGlassIcon size="1.4em" aria-hidden="true" />
              {t('appearancePage.reset')}
            </Button>
          </div>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>{t('appearancePage.hub.preview.title')}</CardTitle>
        </CardHeader>
        <CardContent>
          <AppearancePreview />
        </CardContent>
      </Card>
    </div>
  )
}
