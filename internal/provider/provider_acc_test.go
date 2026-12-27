// Package provider_test holds the acceptance tests (external package;
// acctest imports provider).
package provider_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/vanillauys/terraform-provider-dokploy/internal/acctest"
)

// TestAccProvider_headers reads the rig through a proxy that acts like
// Cloudflare Access: a request without the correct header goes to a login
// page on another host.
func TestAccProvider_headers(t *testing.T) {
	login := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("CF-Access-Client-Secret") != "" {
			t.Error("the login page got the CF-Access-Client-Secret header")
		}
		_, _ = fmt.Fprint(w, "<html>Sign in</html>")
	}))
	defer login.Close()
	rig, err := url.Parse(os.Getenv("DOKPLOY_ENDPOINT"))
	if err != nil {
		t.Fatal(err)
	}
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(rig) }}
	access := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("CF-Access-Client-Secret") != "correct" {
			http.Redirect(w, r, strings.Replace(login.URL, "127.0.0.1", "localhost", 1), http.StatusFound)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	defer access.Close()
	config := func(secret string) string {
		return fmt.Sprintf(`
provider "dokploy" {
  endpoint = %q
  headers  = { "CF-Access-Client-Secret" = %q }
}

data "dokploy_organization" "active" {}
`, access.URL, secret)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      config("wrong"),
				ExpectError: regexp.MustCompile(`invalid API response`),
			},
			{
				Config: config("correct"),
				Check:  resource.TestCheckResourceAttrSet("data.dokploy_organization.active", "id"),
			},
		},
	})
}
