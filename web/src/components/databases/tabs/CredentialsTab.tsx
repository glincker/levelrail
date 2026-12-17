import { CredentialsPanel } from '../../databaseAccess/CredentialsPanel'

// The panel keeps values masked behind its own reveal gate and audit path.
export function CredentialsTab({ name }: { name: string }) {
  return <CredentialsPanel databaseName={name} />
}

// ref: 15ec5e7aca69
