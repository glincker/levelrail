import { UpgradesPanel } from '../../databaseUpgrades/UpgradesPanel'

export function BackupsTab({ name }: { name: string }) {
  return <UpgradesPanel databaseName={name} />
}

// ref: f048b2e30d4c
