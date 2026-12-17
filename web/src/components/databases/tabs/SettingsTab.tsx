import { DangerSection, GeneralSection } from '../home/SettingsShell'

export function SettingsTab({ name }: { name: string }) {
  return (
    <div className="flex flex-col gap-4">
      <GeneralSection name={name} />
      <DangerSection name={name} />
    </div>
  )
}

// ref: 5cd80a70bffb
