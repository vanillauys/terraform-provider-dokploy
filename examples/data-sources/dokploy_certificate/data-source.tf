data "dokploy_certificate" "example" {
  id = "your-certificate-id"
}

data "dokploy_certificate" "wildcard" {
  name = "wildcard-example-com"
}

# A domain does not refer to an uploaded certificate: Traefik selects the
# certificate that matches the host. This output gives the chain to a client.
output "wildcard_certificate_chain" {
  value = data.dokploy_certificate.wildcard.certificate_data
}
