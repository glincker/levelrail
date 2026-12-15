import { Link } from '@tanstack/react-router'

export function AppLink({ name }: { name: string }) {
  return (
    <Link
      to="/apps/$name/overview"
      params={{ name }}
      className="font-medium text-foreground underline-offset-4 hover:underline"
    >
      {name}
    </Link>
  )
}

// ref: 62443408b39a
