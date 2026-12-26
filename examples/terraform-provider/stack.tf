resource "levelrail_project" "stacked" {
  name = "stacked"
}

resource "levelrail_stack" "stacked" {
  name         = "stacked"
  project      = levelrail_project.stacked.name
  drift_policy = "warn"
}
