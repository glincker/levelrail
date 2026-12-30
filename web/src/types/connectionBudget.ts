export interface ConnectionBudgetDatabase {
  database: string
  engine: string
  via: 'direct' | 'pooler'
  limit: number
  limit_source: 'configured' | 'default' | 'pooler'
  reserved: number
  pool_size: number
  this_app: number
  other_apps: number
  other_connections: number
  total: number
  unknown_apps: number
  status: 'ok' | 'over' | 'unknown'
  message: string
}

export interface ConnectionBudget {
  app: string
  current_replicas: number
  replicas: number
  databases: ConnectionBudgetDatabase[]
}

// ref: c122e1faf492
