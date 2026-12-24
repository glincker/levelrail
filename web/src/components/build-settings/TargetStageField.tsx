import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { useGitBuildDetection } from '../../queries/gitBuildSettings'
import {
  dockerfileOf,
  usesRepoDockerfile,
  type BuildSettings,
  type BuildSettingsDraft,
} from './buildSettingsForm'

/** Lists the stages of the repository's Dockerfile, and stays a text field when they cannot be read. */
export function TargetStageField({
  id,
  appName,
  draft,
  settings,
  onChange,
}: Readonly<{
  id: string
  appName: string
  draft: BuildSettingsDraft
  settings: BuildSettings
  onChange: (target: string) => void
}>) {
  const { t } = useTranslation('gitSource')
  const known = usesRepoDockerfile(draft, settings)
  const { data } = useGitBuildDetection(appName, '', known)
  const stages = known
    ? data?.dockerfile_stages?.[dockerfileOf(draft, settings)]
    : undefined

  if (!stages) {
    return (
      <Input
        id={id}
        value={draft.target}
        placeholder={t('buildSettings.targetPlaceholder')}
        spellCheck={false}
        className="font-mono text-xs"
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
    )
  }
  const current = draft.target.trim()
  const selected = stages.find((s) => s === current.toLowerCase()) ?? current
  return (
    <NativeSelect
      id={id}
      className="w-full"
      value={selected}
      onChange={(e) => {
        onChange(e.target.value)
      }}
    >
      <option value="">{t('buildSettings.targetLast')}</option>
      {selected !== '' && !stages.includes(selected) ? (
        <option value={selected}>
          {t('buildSettings.targetMissing', { stage: selected })}
        </option>
      ) : null}
      {stages.map((stage) => (
        <option key={stage} value={stage}>
          {stage}
        </option>
      ))}
    </NativeSelect>
  )
}
