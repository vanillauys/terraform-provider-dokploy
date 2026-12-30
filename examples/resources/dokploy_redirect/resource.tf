# Traefik compares the expression with the full request URL, not only the path.
resource "dokploy_redirect" "legacy_blog" {
  application_id = dokploy_application.web.id
  regex          = "^https?://([^/]+)/blog/(.*)"
  replacement    = "https://$1/posts/$2"
  permanent      = true
}
