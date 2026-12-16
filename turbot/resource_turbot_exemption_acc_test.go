package turbot

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform/helper/resource"
	"github.com/hashicorp/terraform/terraform"
	"github.com/turbot/terraform-provider-turbot/apiClient"
)

// These run against a live workspace: a person runs them, with TF_ACC=1. TestAccExemption needs
// Guardrails 5.61 or later with exemptions on (feature flag GUARDRAILS) and the aws-s3 mod;
// TestAccExemptionNotificationPlan needs Guardrails 5.63 or later with the Notifications preview on as
// well. Every guardrail runs in Check, with filters that match nothing, so nothing alarms, and every
// exemption's filter matches nothing either. Every title starts with tf-acc-.

const (
	testAccExemptionFilter  = "tags:tf-acc-exemption=none"
	testAccExemptionFilter2 = "tags:tf-acc-exemption=nothing"
	testAccExemptionReason  = "tf-acc: an exemption that matches nothing"
)

// testAccExemptionGuardrails is two guardrails an exemption can name, and a Resource typed filter.
const testAccExemptionGuardrails = `
resource "turbot_guardrail" "one" {
	type            = "` + testGuardrailEncryptionType + `"
	title           = "tf-acc-exemption-guardrail-1"
	mode            = "Check"
	account_filter  = "` + testAccGuardrailNoAccount + `"
	resource_filter = "` + testAccGuardrailNoBucket + `"
}

resource "turbot_guardrail" "two" {
	type            = "tmod:@turbot/aws-s3#/guardrail/types/bucketVersioningGuardrail"
	title           = "tf-acc-exemption-guardrail-2"
	mode            = "Check"
	account_filter  = "` + testAccGuardrailNoAccount + `"
	resource_filter = "` + testAccGuardrailNoBucket + `"
}

resource "turbot_typed_filter" "resource" {
	title  = "tf-acc-exemption-filter"
	type   = "Resource"
	filter = "` + testAccExemptionFilter + `"
}
`

func testAccExemptionConfig(body string) string {
	return testAccExemptionGuardrails + `
resource "turbot_exemption" "test" {
` + body + `
}
`
}

const testAccExemptionFirst = `
	guardrails      = [turbot_guardrail.one.id]
	effect          = "CHECK"
	reason          = "` + testAccExemptionReason + `"
	resource_filter = "` + testAccExemptionFilter + `"
	expires         = "2030-03-31"`

// testAccExemptionEveryField changes every argument but the plan: guardrails, effect, reason, filter,
// expires (now as a time in another zone), title, description, akas and tags.
const testAccExemptionEveryField = `
	guardrails      = [turbot_guardrail.one.id, turbot_guardrail.two.id]
	effect          = "MUTE"
	reason          = "tf-acc: reviewed again"
	resource_filter = "` + testAccExemptionFilter2 + `"
	expires         = "2030-04-01T09:30:00+02:00"
	title           = "tf-acc-exemption"
	description     = "an acceptance exemption"
	akas            = ["tf-acc-exemption-aka"]
	tags            = { keep = "a", drop = "b" }`

func testAccCheckExemptionDestroy(s *terraform.State) error {
	client := testAccProvider.Meta().(*apiClient.Client)
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "turbot_exemption" {
			continue
		}
		if _, err := client.ReadExemption(rs.Primary.ID); !apiClient.IsExemptionNotFound(err) {
			return fmt.Errorf("expected exemption %s to be gone, got %v", rs.Primary.ID, err)
		}
	}
	return testAccCheckGuardrailDestroy(s)
}

// testAccCheckExemptionOnServer reads the exemption from the workspace and checks it with the function.
func testAccCheckExemptionOnServer(name string, check func(*apiClient.Exemption) error) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		rs, ok := state.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("not found: %s", name)
		}
		exemption, err := testAccProvider.Meta().(*apiClient.Client).ReadExemption(rs.Primary.ID)
		if err != nil {
			return err
		}
		return check(exemption)
	}
}

func TestAccExemption(t *testing.T) {
	name := "turbot_exemption.test"
	var originalId string
	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckExemptionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccExemptionConfig(testAccExemptionFirst),
				Check: resource.ComposeTestCheckFunc(
					testAccRememberId(name, &originalId),
					resource.TestCheckResourceAttr(name, "effect", "CHECK"),
					resource.TestCheckResourceAttr(name, "resource_filter", testAccExemptionFilter),
					resource.TestCheckResourceAttr(name, "expires", "2030-03-31"),
					resource.TestCheckResourceAttr(name, "title", testAccExemptionReason),
					resource.TestCheckResourceAttr(name, "guardrails.#", "1"),
					testAccCheckExemptionOnServer(name, func(e *apiClient.Exemption) error {
						if !sameExemptionExpiry(e.Expires, "2030-03-31T00:00:00Z") {
							return fmt.Errorf("the workspace holds expires %q", e.Expires)
						}
						return nil
					}),
				),
			},
			{
				Config: testAccExemptionConfig(testAccExemptionEveryField),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSameId(name, &originalId),
					resource.TestCheckResourceAttr(name, "effect", "MUTE"),
					resource.TestCheckResourceAttr(name, "reason", "tf-acc: reviewed again"),
					resource.TestCheckResourceAttr(name, "resource_filter", testAccExemptionFilter2),
					resource.TestCheckResourceAttr(name, "title", "tf-acc-exemption"),
					resource.TestCheckResourceAttr(name, "description", "an acceptance exemption"),
					resource.TestCheckResourceAttr(name, "akas.0", "tf-acc-exemption-aka"),
					resource.TestCheckResourceAttr(name, "tags.drop", "b"),
					resource.TestCheckResourceAttr(name, "guardrails.#", "2"),
					testAccCheckExemptionOnServer(name, func(e *apiClient.Exemption) error {
						if len(e.GuardrailIds) != 2 || !sameExemptionExpiry(e.Expires, "2030-04-01T07:30:00Z") {
							return fmt.Errorf("the workspace holds guardrails %v expires %q", e.GuardrailIds, e.Expires)
						}
						return nil
					}),
				),
			},
			{
				// Filter text to a typed filter, and the last effect.
				Config: testAccExemptionConfig(strings.NewReplacer(
					`resource_filter = "`+testAccExemptionFilter2+`"`, `resource_filter_id = turbot_typed_filter.resource.id`,
					`"MUTE"`, `"ENFORCE_IF_NEW"`,
				).Replace(testAccExemptionEveryField)),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSameId(name, &originalId),
					resource.TestCheckResourceAttr(name, "effect", "ENFORCE_IF_NEW"),
					resource.TestCheckResourceAttr(name, "resource_filter", ""),
					resource.TestCheckResourceAttrPair(name, "resource_filter_id", "turbot_typed_filter.resource", "id"),
				),
			},
			{
				// An import holds expires in the workspace's form, the same instant.
				ResourceName:            name,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"expires"},
			},
			{
				// And back to filter text, with the expiry, the description and a tag removed.
				Config: testAccExemptionConfig(`
	guardrails      = [turbot_guardrail.one.id, turbot_guardrail.two.id]
	effect          = "ENFORCE_IF_NEW"
	reason          = "tf-acc: reviewed again"
	resource_filter = "` + testAccExemptionFilter + `"
	title           = "tf-acc-exemption"
	akas            = ["tf-acc-exemption-aka"]
	tags            = { keep = "a" }`),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSameId(name, &originalId),
					resource.TestCheckResourceAttr(name, "resource_filter", testAccExemptionFilter),
					resource.TestCheckResourceAttr(name, "resource_filter_id", ""),
					resource.TestCheckResourceAttr(name, "expires", ""),
					resource.TestCheckResourceAttr(name, "description", ""),
					resource.TestCheckNoResourceAttr(name, "tags.drop"),
					testAccCheckExemptionOnServer(name, func(e *apiClient.Exemption) error {
						if e.Expires != "" || e.ResourceFilterId != "" {
							return fmt.Errorf("the workspace holds expires %q filter id %q", e.Expires, e.ResourceFilterId)
						}
						return nil
					}),
				),
			},
			{
				Config:      testAccExemptionConfig(testAccExemptionFirst + "\n\tresource_filter_id = turbot_typed_filter.resource.id"),
				ExpectError: regexp.MustCompile("not both"),
			},
			{
				Config:      testAccExemptionConfig(strings.Replace(testAccExemptionFirst, `[turbot_guardrail.one.id]`, `[]`, 1)),
				ExpectError: regexp.MustCompile("To remove the exemption, destroy it"),
			},
			{
				Config:      testAccExemptionConfig(strings.Replace(testAccExemptionFirst, `"CHECK"`, `"EXEMPT"`, 1)),
				ExpectError: regexp.MustCompile("effect must be one of CHECK, MUTE, ENFORCE_IF_NEW"),
			},
			{
				PreConfig: func() { testAccDeleteExemption(t, originalId) },
				Config:    testAccExemptionConfig(testAccExemptionFirst),
				Check:     testAccCheckDifferentId(name, &originalId),
			},
		},
	})
}

func testAccDeleteExemption(t *testing.T, id string) {
	if err := testAccProvider.Meta().(*apiClient.Client).DeleteExemption(id); err != nil {
		t.Fatalf("deleting exemption %s outside Terraform: %s", id, err)
	}
}

// notification_plan_id named, by id and by the built-in plan's aka, then removed. The plan's
// defaults are put back when the test ends.
func TestAccExemptionNotificationPlan(t *testing.T) {
	name := "turbot_exemption.test"
	defaults := testAccKeepNotificationPlanDefaults(t)
	plan := `
resource "turbot_notification_plan" "exemption" {
	kind  = "guardrail"
	title = "tf-acc-exemption-plan"
	rules = jsonencode(` + testAccPlanRules + `)
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheck(t) },
		Providers: testAccProviders,
		CheckDestroy: resource.ComposeTestCheckFunc(
			testAccCheckExemptionDestroy,
			testAccCheckNotificationPlanDestroy(defaults),
		),
		Steps: []resource.TestStep{
			{
				Config: plan + testAccExemptionConfig(testAccExemptionFirst+"\n\tnotification_plan_id = turbot_notification_plan.exemption.id"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(name, "notification_plan_id", "turbot_notification_plan.exemption", "id"),
				),
			},
			{
				Config: plan + testAccExemptionConfig(testAccExemptionFirst+"\n\tnotification_plan_id = \"turbot://notificationPlan/guardrail\""),
				Check:  resource.TestCheckResourceAttr(name, "notification_plan_id", "turbot://notificationPlan/guardrail"),
			},
			{
				ResourceName:            name,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"expires", "notification_plan_id"},
			},
			{
				Config: plan + testAccExemptionConfig(testAccExemptionFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(name, "notification_plan_id", ""),
					testAccCheckExemptionOnServer(name, func(e *apiClient.Exemption) error {
						if e.NotificationPlanId() != "" {
							return fmt.Errorf("the exemption still names plan %s", e.NotificationPlanId())
						}
						return nil
					}),
				),
			},
		},
	})
}
