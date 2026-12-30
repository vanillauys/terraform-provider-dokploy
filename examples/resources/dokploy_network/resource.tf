# An application or a database needs an overlay network. Networks are immutable:
# a change to any attribute replaces the network.
resource "dokploy_network" "backend" {
  name   = "backend-net"
  driver = "overlay"

  # A compose service of type docker-compose can attach only with this flag.
  attachable = true

  # Optional. Without ipam, Docker selects the address pool.
  ipam = {
    config = [{ subnet = "172.28.0.0/16" }]
  }
}

# The attachment applies on the next deploy of the application.
resource "dokploy_application" "api" {
  name           = "api"
  environment_id = dokploy_project.example.production_environment_id
  network_ids    = [dokploy_network.backend.id]

  docker = {
    image = "ghcr.io/my-org/api:1.4.2"
  }
}
