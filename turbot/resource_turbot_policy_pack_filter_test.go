package turbot

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/hashicorp/terraform/terraform"
)

// validateWarnings validates a resource's configuration and returns the warnings it raises.
func validateWarnings(t *testing.T, resource string, args map[string]interface{}) []string {
	t.Helper()
	p := Provider().(*schema.Provider)
	warnings, errs := p.ValidateResource(resource, terraform.NewResourceConfigRaw(args))
	if len(errs) > 0 {
		t.Fatalf("the configuration is not valid: %v", errs)
	}
	return warnings
}

func TestPolicyPackFilterWarnsThatItIsNotSupported(t *testing.T) {
	warnings := validateWarnings(t, "turbot_policy_pack", map[string]interface{}{
		"title": "Example", "filter": "resourceType:bucket",
	})
	if len(warnings) != 1 {
		t.Fatalf("want one warning, got %v", warnings)
	}
	for _, want := range []string{"filter", "not supported for policy packs", "removed in a later version", "turbot_policy_pack_attachment"} {
		if !strings.Contains(warnings[0], want) {
			t.Errorf("the warning %q does not say %q", warnings[0], want)
		}
	}
}

func TestPolicyPackWithoutFilterShowsNoWarning(t *testing.T) {
	if warnings := validateWarnings(t, "turbot_policy_pack", map[string]interface{}{"title": "Example"}); len(warnings) != 0 {
		t.Fatalf("want no warning, got %v", warnings)
	}
}

func TestSmartFolderFilterShowsNoWarning(t *testing.T) {
	warnings := validateWarnings(t, "turbot_smart_folder", map[string]interface{}{
		"title": "Example", "filter": "resourceType:bucket",
	})
	if len(warnings) != 0 {
		t.Fatalf("want no warning, got %v", warnings)
	}
}

// A configuration that already sets filter plans no change, and the argument is still accepted.
func TestPolicyPackFilterPlansNoChange(t *testing.T) {
	p := Provider().(*schema.Provider)
	config := terraform.NewResourceConfigRaw(map[string]interface{}{
		"title": "Example", "filter": "resourceType:bucket",
	})
	state := &terraform.InstanceState{
		ID: "123456789012",
		Attributes: map[string]string{
			"id":            "123456789012",
			"parent":        "tmod:@turbot/turbot#/",
			"parent_akas.#": "0",
			"title":         "Example",
			"filter":        "resourceType:bucket",
		},
	}
	diff, err := p.Diff(&terraform.InstanceInfo{Type: "turbot_policy_pack"}, state, config)
	if err != nil {
		t.Fatalf("planning: %s", err)
	}
	if diff != nil && !diff.Empty() {
		t.Fatalf("want no change, got %v", diff)
	}
}
