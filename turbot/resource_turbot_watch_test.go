package turbot

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform/helper/resource"
	"github.com/hashicorp/terraform/terraform"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"github.com/turbot/terraform-provider-turbot/errors"
)

// test suites
func TestAccWatch_Basic(t *testing.T) {
	resourceName := "turbot_watch.test"
	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckWatchDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccWatchConfig(),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckFolderExists("turbot_folder.test"),
					testAccCheckWatchExists("turbot_watch.test"),
					resource.TestCheckResourceAttr("turbot_watch.test", "action", "tmod:@turbot/firehose-aws-sns#/action/types/router"),
				),
			},
			{
				Config: testAccWatchUpdateFilterConfig(),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckWatchExists("turbot_watch.test"),
					resource.TestCheckResourceAttr("turbot_watch.test", "action", "tmod:@turbot/firehose-aws-sns#/action/types/router"),
				),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"filters"},
			},
		},
	})
}

// configs
func testAccWatchConfig() string {
	return `
	resource "turbot_folder" "test" {
		parent = "tmod:@turbot/turbot#/"
		title = "provider_test"
		description = "test folder"
	}

	resource "turbot_watch" "test" {
		resource = turbot_folder.test.id
		action   = "tmod:@turbot/firehose-aws-sns#/action/types/router"
		filters  = ["resourceId:${turbot_folder.test.id} level:self,descendant"]
	}`
}

func testAccWatchUpdateFilterConfig() string {
	return `
	resource "turbot_folder" "test" {
		parent = "tmod:@turbot/turbot#/"
		title = "provider_test"
		description = "test folder"
	}

	resource "turbot_watch" "test" {
		resource = turbot_folder.test.id
		action   = "tmod:@turbot/firehose-aws-sns#/action/types/router"
		filters  = ["resourceId:${turbot_folder.test.id} level:self"]
	}`
}

// helper functions
func testAccCheckWatchExists(resource string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		rs, ok := state.RootModule().Resources[resource]
		if !ok {
			return fmt.Errorf("not found: %s", resource)
		}
		if rs.Primary.ID == "" {
			return fmt.Errorf("no Record ID is set")
		}
		client := testAccProvider.Meta().(*apiClient.Client)
		_, err := client.ReadWatch(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error fetching item with resource %s. %s", resource, err)
		}
		return nil
	}
}

func testAccCheckWatchDestroy(s *terraform.State) error {
	client := testAccProvider.Meta().(*apiClient.Client)
	for _, rs := range s.RootModule().Resources {
		if rs.Type == "turbot_watch" {
			_, err := client.ReadWatch(rs.Primary.ID)
			if err == nil {
				return fmt.Errorf("alert still exists")
			}
			if !errors.NotFoundError(err) {
				return fmt.Errorf("expected 'not found' error, got %s", err)
			}
		}
	}

	return nil
}

// description and handler are set by Guardrails and read back: the update has no field to send either with. A value in
// the configuration is ignored, so it plans no change on create, after it and when it differs from what Guardrails
// holds, and each one shows a deprecation warning.
func TestWatchIgnoresDeprecatedArguments(t *testing.T) {
	c := lifecycleCase{resource: "turbot_watch", read: "watch"}
	f := c.server(t)
	d := c.driver(t, f)
	args := map[string]interface{}{
		"resource": lifecycleParentID, "action": lifecycleAction, "filters": []interface{}{"title:a"},
		"description": "set in the configuration", "handler": map[string]interface{}{"action": "tmod:@turbot/test#/action/types/other"},
	}

	warnings, errs := d.p.ValidateResource("turbot_watch", terraform.NewResourceConfigRaw(args))
	if len(errs) > 0 {
		t.Fatalf("the configuration is not valid: %v", errs)
	}
	for _, arg := range []string{"description", "handler"} {
		found := false
		for _, warning := range warnings {
			found = found || strings.Contains(warning, arg) && strings.Contains(warning, "DEPRECATED")
		}
		if !found {
			t.Errorf("setting %s shows no deprecation warning, the warnings are %q", arg, warnings)
		}
	}

	state, err := d.create(args)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	if got := f.input("createWatch"); got["description"] != nil || got["handler"] != nil {
		t.Errorf("the create sent description or handler: %v", got)
	}
	// What Guardrails holds is what the read brings back: the handler it built from the action, and no description.
	if state.Attributes["handler.action"] != lifecycleAction || state.Attributes["description"] != "" {
		t.Errorf("the state holds what the configuration said, not what Guardrails holds: %v", state.Attributes)
	}
	for _, step := range []struct {
		name  string
		state *terraform.InstanceState
	}{{"after the apply", state}, {"after a read", mustRefresh(t, d, state)}} {
		if diff := d.plan(step.state, args); !diff.Empty() {
			t.Errorf("%s, the plan changes %v, want no change", step.name, changedAttributes(diff))
		}
	}
	// A change to the arguments that are used still plans, and sends no description or handler.
	changed := with(args, lifecycleChange{arg: "filters", value: []interface{}{"title:b"}})
	diff := d.plan(state, changed)
	if got := plannedArguments(diff); strings.Join(got, ",") != "filters" {
		t.Fatalf("changing filters plans %v, want only filters", got)
	}
	f.forget()
	if _, err := d.p.Apply(d.info, state, diff); err != nil {
		t.Fatalf("update: %s", err)
	}
	if got := f.input("updateWatch"); got["description"] != nil || got["handler"] != nil || !jsonEqual(got["filters"], []interface{}{"title:b"}) {
		t.Errorf("the update sent %v", got)
	}
}

func mustRefresh(t *testing.T, d *lifecycleDriver, state *terraform.InstanceState) *terraform.InstanceState {
	t.Helper()
	refreshed, err := d.refresh(state)
	if err != nil || refreshed == nil {
		t.Fatalf("refresh: %v, %v", refreshed, err)
	}
	return refreshed
}
