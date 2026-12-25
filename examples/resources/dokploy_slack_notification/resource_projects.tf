# Report on one project only. The project filter applies to app_deploy,
# app_build_error, database_backup, and volume_backup. Omit project_ids to
# report on every project. Dokploy v0.32.0 added the attribute.
resource "dokploy_slack_notification" "shop" {
  name    = "shop-deploys"
  channel = "#shop"

  webhook_url_wo         = var.slack_webhook_url
  webhook_url_wo_version = 1

  app_deploy      = true
  app_build_error = true
  project_ids     = [dokploy_project.shop.id]
}
