// Wire types for the feature-flag resource, matching
// internal/api/feature_flags.go's featureFlagResource exactly: same
// field names, same snake_case JSON tags.

export type FeatureFlagOperator = 'equals' | 'in'

export interface FeatureFlagRule {
  attribute: string
  operator: FeatureFlagOperator
  values: string[]
}

// GET/POST/PUT /api/v1/apps/{name}/flags response shape.
export interface FeatureFlag {
  id: string
  key: string
  name: string
  description?: string
  service_name: string
  enabled: boolean
  rollout_percentage: number
  created_at: string
  updated_at: string
  environments?: Record<string, boolean>
  rules?: FeatureFlagRule[]
}

// POST /api/v1/apps/{name}/flags request body. `key` is read on create
// only; PUT ignores it (the server never lets an update rewrite it).
// PUT keeps environments and rules when absent, and clears them when empty.
export interface FeatureFlagRequest {
  key?: string
  name: string
  description?: string
  enabled: boolean
  rollout_percentage: number
  environments?: Record<string, boolean>
  rules?: FeatureFlagRule[]
}

export interface FeatureFlagEvaluation {
  environment: string
  identifier: string
  attributes: Record<string, string>
}
