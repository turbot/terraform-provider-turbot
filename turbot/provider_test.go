package turbot

import (
	"github.com/hashicorp/terraform/helper/schema"
	"github.com/hashicorp/terraform/terraform"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"strings"
	"testing"
)

var testAccProviders map[string]terraform.ResourceProvider
var testAccProvider *schema.Provider

func init() {
	testAccProvider = Provider().(*schema.Provider)
	testAccProviders = map[string]terraform.ResourceProvider{
		"turbot": testAccProvider,
	}
}

func TestProvider(t *testing.T) {
	if err := Provider().(*schema.Provider).InternalValidate(); err != nil {
		t.Fatalf("err: %s", err)
	}
}

func TestProvider_impl(t *testing.T) {
	var _ = Provider()
}

func testAccPreCheck(t *testing.T) {
	_, err := apiClient.GetCredentials(apiClient.ClientConfig{})
	if err != nil {
		t.Fatal("No credentials are set - either set TURBOT_ACCESS_KEY, TURBOT_SECRET_KEY and TURBOT_WORKSPACE or populate the file ~/.config/turbot/credentials.yml")
	}
}

// A provider block with one key and not the other stops, and the message names the missing one.
// The check runs before any request, so no server is needed.
func TestProviderConfigureOneKeyInBlock(t *testing.T) {
	for _, test := range []struct{ set, missing string }{
		{"access_key", "secret_key"},
		{"secret_key", "access_key"},
	} {
		t.Run(test.set, func(t *testing.T) {
			t.Setenv("TURBOT_ACCESS_KEY", "ENV-AK")
			t.Setenv("TURBOT_SECRET_KEY", "ENV-SK")
			t.Setenv("TURBOT_WORKSPACE", "env.example.com")
			d := schema.TestResourceDataRaw(t, Provider().(*schema.Provider).Schema, map[string]interface{}{
				test.set:    "BLOCK-KEY",
				"workspace": "block.example.com",
			})
			_, err := providerConfigure(d)
			if err == nil {
				t.Fatalf("a block with only %s must be an error", test.set)
			}
			want := "sets " + test.set + " but not " + test.missing
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error %q does not say %q", err.Error(), want)
			}
		})
	}
}
