# Nightly cleanup inside the container of an application.
resource "dokploy_schedule" "prune" {
  name            = "nightly-prune"
  schedule_type   = "application"
  service_id      = dokploy_application.web.id
  cron_expression = "0 3 * * *"
  command         = "node scripts/prune.js"
  timezone        = "Africa/Johannesburg"
}

# A job on the Dokploy host takes no service_id. Dokploy runs the script with
# bash. The schema requires command, but Dokploy ignores it for this target.
resource "dokploy_schedule" "host_df" {
  name            = "disk-report"
  schedule_type   = "dokploy-server"
  cron_expression = "0 8 * * 1"
  command         = "df -h /"
  script          = "df -h /"
}

# A job in the container of a database (Dokploy v0.32.1 and later).
resource "dokploy_schedule" "vacuum" {
  name            = "weekly-vacuum"
  schedule_type   = "postgres"
  service_id      = dokploy_postgres.db.id
  cron_expression = "0 4 * * 0"
  command         = "psql -U app -d app -c 'VACUUM ANALYZE'"
}
