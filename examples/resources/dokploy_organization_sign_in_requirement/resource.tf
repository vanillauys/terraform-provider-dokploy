# The API key must belong to the owner of its active organization, and that
# user must have two-factor authentication on.
resource "dokploy_organization_sign_in_requirement" "this" {
  requirement = "two_factor"
}
