import { useTranslation } from 'react-i18next'
import { SAVE_EFFECTS, type SavedSetting } from '../lib/saveEffects'

/** One quiet line beside Save saying what saving does to what is running. */
export function SaveEffect({
  setting,
  dirty,
  copies,
}: Readonly<{
  setting: SavedSetting
  dirty: boolean
  /** Running copies, when the page knows; unknown is treated as many. */
  copies?: number
}>) {
  const { t } = useTranslation('resources', {
    keyPrefix: 'saveEffect',
    useSuspense: false,
  })
  const effect = SAVE_EFFECTS[setting]
  if (!dirty || effect === 'none') return null
  // With several copies a gap is not ruled out either, so none is promised.
  const key =
    effect !== 'replace'
      ? effect
      : copies !== undefined && copies <= 1
        ? 'replaceOne'
        : 'replaceMany'
  return (
    <p role="status" className="text-xs text-muted-foreground">
      {t(key)}
    </p>
  )
}

// ref: d1df63ca5b95
