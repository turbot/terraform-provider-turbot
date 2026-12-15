package turbot

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform/helper/resource"
	"github.com/hashicorp/terraform/terraform"
	"github.com/turbot/terraform-provider-turbot/apiClient"
)

// These run against a workspace whose Guardrails is 5.63 or later, with the Notifications preview
// (feature flag NOTIFICATIONS_V2) on. A person runs them: they need TF_ACC=1 and a live workspace.
// Every title starts with tf-acc-, no plan is named by a guardrail or an exemption, and the default
// of each plan kind and each template case is read first and put back when the test ends, so a
// workspace's own defaults survive a run.

// testAccNotificationClient is a client of its own, for what the tests do outside Terraform.
func testAccNotificationClient(t *testing.T) *apiClient.Client {
	t.Helper()
	client, err := apiClient.CreateClient(apiClient.ClientConfig{})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// testAccKeepNotificationPlanDefaults reads the default plan of each kind (kind to id) and makes it
// the default again when the test ends, after Terraform has destroyed what the test made.
func testAccKeepNotificationPlanDefaults(t *testing.T) map[string]string {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests need TF_ACC and a workspace")
	}
	client := testAccNotificationClient(t)
	plans, err := client.ListNotificationPlans()
	if err != nil {
		t.Fatal(err)
	}
	defaults := map[string]string{}
	for _, plan := range plans {
		if plan.IsDefault {
			defaults[plan.Kind] = plan.Id
		}
	}
	t.Cleanup(func() {
		for kind, id := range defaults {
			if err := client.MakeNotificationPlanDefault(id); err != nil {
				t.Errorf("putting back the default %s plan %s: %s", kind, id, err)
			}
		}
	})
	return defaults
}

// testAccKeepNotificationTemplateDefaults is the same for the default template of each kind and
// sender (keyed kind/sender).
func testAccKeepNotificationTemplateDefaults(t *testing.T) map[string]string {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests need TF_ACC and a workspace")
	}
	client := testAccNotificationClient(t)
	templates, err := client.ListNotificationTemplates()
	if err != nil {
		t.Fatal(err)
	}
	defaults := map[string]string{}
	for _, template := range templates {
		if template.IsDefault {
			defaults[template.Kind+"/"+template.Sender] = template.Id
		}
	}
	t.Cleanup(func() {
		for key, id := range defaults {
			if err := client.MakeNotificationTemplateDefault(id); err != nil {
				t.Errorf("putting back the default template %s (%s): %s", key, id, err)
			}
		}
	})
	return defaults
}

func testAccNotificationPlanConfig(kind, title, description, rules, reminders, isDefault string) string {
	extra := ""
	if description != "" {
		extra += fmt.Sprintf("\n\tdescription = %q", description)
	}
	if reminders != "" {
		extra += "\n\treminders   = jsonencode(" + reminders + ")"
	}
	if isDefault != "" {
		extra += "\n\tis_default  = " + isDefault
	}
	return fmt.Sprintf(`
resource "turbot_notification_plan" "test" {
	kind  = "%s"
	title = "%s"
	rules = jsonencode(%s)%s
}
`, kind, title, rules, extra)
}

const (
	testAccPlanRules        = `[{ name = "ops", kinds = ["episode"], email = { to = ["tf-acc@example.com"] } }]`
	testAccPlanRulesChanged = `[{ name = "ops", kinds = ["episode", "announcement"], email = { to = ["tf-acc@example.com"] } }]`
	testAccPlanReminders    = `[{ waitAtLeast = "2d", warnBefore = "5d" }]`
)

func testAccCheckNotificationPlanDefault(name string, want bool) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		rs, ok := state.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("not found: %s", name)
		}
		plan, err := testAccProvider.Meta().(*apiClient.Client).ReadNotificationPlan(rs.Primary.ID)
		if err != nil {
			return err
		}
		if plan.IsDefault != want {
			return fmt.Errorf("plan %s is default %v, want %v", plan.Id, plan.IsDefault, want)
		}
		return nil
	}
}

// testAccCheckNotificationPlanDestroy checks the plans the test made are gone, and that each kind's
// default is a plan that was there before the test: the one that was the default, or the built-in
// plan, which a destroyed default leaves behind.
func testAccCheckNotificationPlanDestroy(before map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		client := testAccProvider.Meta().(*apiClient.Client)
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "turbot_notification_plan" {
				continue
			}
			if _, err := client.ReadNotificationPlan(rs.Primary.ID); !apiClient.IsNotificationPlanNotFound(err) {
				return fmt.Errorf("expected notification plan %s to be gone, got %v", rs.Primary.ID, err)
			}
		}
		for _, kind := range notificationPlanKinds {
			builtIn, err := client.ReadNotificationPlan(apiClient.BuiltInNotificationPlanAka(kind))
			if err != nil {
				return err
			}
			plans, err := client.ListNotificationPlans()
			if err != nil {
				return err
			}
			for _, plan := range plans {
				if plan.Kind == kind && plan.IsDefault && plan.Id != builtIn.Id && plan.Id != before[kind] {
					return fmt.Errorf("the default %s plan is %s, which the test made", kind, plan.Id)
				}
			}
		}
		return nil
	}
}

func testAccDeleteNotificationPlan(t *testing.T, id string) {
	client := testAccProvider.Meta().(*apiClient.Client)
	if err := client.DeleteNotificationPlan(id); err != nil {
		t.Fatalf("deleting notification plan %s outside Terraform: %s", id, err)
	}
}

func TestAccNotificationPlan(t *testing.T) {
	for _, kind := range notificationPlanKinds {
		t.Run(kind, func(t *testing.T) {
			name := "turbot_notification_plan.test"
			var originalId string
			defaults := testAccKeepNotificationPlanDefaults(t)
			resource.Test(t, resource.TestCase{
				PreCheck:     func() { testAccPreCheck(t) },
				Providers:    testAccProviders,
				CheckDestroy: testAccCheckNotificationPlanDestroy(defaults),
				Steps: []resource.TestStep{
					{
						Config: testAccNotificationPlanConfig(kind, "tf-acc-plan", "", testAccPlanRules, "", ""),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(name, "kind", kind),
							resource.TestCheckResourceAttr(name, "title", "tf-acc-plan"),
							resource.TestCheckResourceAttr(name, "is_default", "false"),
							resource.TestCheckResourceAttr(name, "reminders", ""),
							testAccRememberId(name, &originalId),
						),
					},
					{
						// Every field that can be updated: title, description, rules and reminders.
						Config: testAccNotificationPlanConfig(kind, "tf-acc-plan-renamed", "an acceptance plan", testAccPlanRulesChanged, testAccPlanReminders, ""),
						Check: resource.ComposeTestCheckFunc(
							testAccCheckSameId(name, &originalId),
							resource.TestCheckResourceAttr(name, "title", "tf-acc-plan-renamed"),
							resource.TestCheckResourceAttr(name, "description", "an acceptance plan"),
							resource.TestCheckResourceAttrSet(name, "reminders"),
						),
					},
					{
						ResourceName:      name,
						ImportState:       true,
						ImportStateVerify: true,
					},
					{
						Config: testAccNotificationPlanConfig(kind, "tf-acc-plan-renamed", "an acceptance plan", testAccPlanRulesChanged, testAccPlanReminders, "true"),
						Check: resource.ComposeTestCheckFunc(
							testAccCheckSameId(name, &originalId),
							testAccCheckNotificationPlanDefault(name, true),
						),
					},
					{
						// Removing is_default makes the built-in plan the default again.
						Config: testAccNotificationPlanConfig(kind, "tf-acc-plan-renamed", "", testAccPlanRulesChanged, "", ""),
						Check: resource.ComposeTestCheckFunc(
							testAccCheckSameId(name, &originalId),
							testAccCheckNotificationPlanDefault(name, false),
							resource.TestCheckResourceAttr(name, "description", ""),
							// Removing reminders puts the shipped schedule back, which reads as left out.
							resource.TestCheckResourceAttr(name, "reminders", ""),
						),
					},
					{
						// A plan's kind is set when it is made.
						Config:      testAccNotificationPlanConfig(otherNotificationPlanKind(kind), "tf-acc-plan-renamed", "", testAccPlanRulesChanged, "", ""),
						ExpectError: regexp.MustCompile("Make a new `turbot_notification_plan` instead"),
					},
					{
						PreConfig: func() { testAccDeleteNotificationPlan(t, originalId) },
						Config:    testAccNotificationPlanConfig(kind, "tf-acc-plan-renamed", "", testAccPlanRulesChanged, "", ""),
						Check:     testAccCheckDifferentId(name, &originalId),
					},
					{
						// Destroying the default restores the built-in one first.
						Config: testAccNotificationPlanConfig(kind, "tf-acc-plan-renamed", "", testAccPlanRulesChanged, "", "true"),
						Check:  testAccCheckNotificationPlanDefault(name, true),
					},
				},
			})
		})
	}
}

func otherNotificationPlanKind(kind string) string {
	if kind == "workspace" {
		return "guardrail"
	}
	return "workspace"
}

func TestAccNotificationPlanBuiltInIsReadNotImported(t *testing.T) {
	config := `
data "turbot_notification_plan" "builtin" {
	id = "turbot://notificationPlan/guardrail"
}

resource "turbot_notification_plan" "test" {
	kind  = "guardrail"
	title = "tf-acc-plan-data"
	rules = jsonencode(` + testAccPlanRules + `)
}

data "turbot_notification_plan" "mine" {
	title = turbot_notification_plan.test.title
}
`
	defaults := testAccKeepNotificationPlanDefaults(t)
	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckNotificationPlanDestroy(defaults),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.turbot_notification_plan.builtin", "built_in", "true"),
					resource.TestCheckResourceAttr("data.turbot_notification_plan.builtin", "kind", "guardrail"),
					resource.TestCheckResourceAttrPair("data.turbot_notification_plan.mine", "id", "turbot_notification_plan.test", "id"),
				),
			},
			{
				ResourceName:  "turbot_notification_plan.test",
				ImportState:   true,
				ImportStateId: "turbot://notificationPlan/guardrail",
				ExpectError:   regexp.MustCompile("built in"),
			},
		},
	})
}

func testAccNotificationTemplateConfig(resourceName, title, description, kind, sender, subject, body, isDefault string) string {
	extra := ""
	if description != "" {
		extra += fmt.Sprintf("\n\tdescription = %q", description)
	}
	if subject != "" {
		extra += fmt.Sprintf("\n\tsubject     = %q", subject)
	}
	if isDefault != "" {
		extra += "\n\tis_default  = " + isDefault
	}
	return fmt.Sprintf(`
resource "turbot_notification_template" "%s" {
	title  = "%s"
	kind   = "%s"
	sender = "%s"
	body   = %q%s
}
`, resourceName, title, kind, sender, body, extra)
}

func testAccNotificationTemplateBody(sender, text string) string {
	if sender == "slack" {
		return `{"text": "` + text + `"}`
	}
	return "<p>" + text + "</p>"
}

func testAccNotificationTemplateSubject(sender, text string) string {
	if sender == "slack" {
		return ""
	}
	return text
}

func testAccCheckNotificationTemplateDefault(name string, want bool) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		rs, ok := state.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("not found: %s", name)
		}
		template, err := testAccProvider.Meta().(*apiClient.Client).ReadNotificationTemplate(rs.Primary.ID)
		if err != nil {
			return err
		}
		if template.IsDefault != want {
			return fmt.Errorf("template %s is default %v, want %v", template.Id, template.IsDefault, want)
		}
		return nil
	}
}

// testAccCheckNotificationTemplateDestroy checks the templates the test made are gone, and that the
// default of each case is a template that was there before the test: the one that was the default,
// or the shipped template, which a destroyed default leaves behind.
func testAccCheckNotificationTemplateDestroy(before map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		client := testAccProvider.Meta().(*apiClient.Client)
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "turbot_notification_template" {
				continue
			}
			if _, err := client.ReadNotificationTemplate(rs.Primary.ID); !apiClient.IsNotificationTemplateNotFound(err) {
				return fmt.Errorf("expected notification template %s to be gone, got %v", rs.Primary.ID, err)
			}
		}
		templates, err := client.ListNotificationTemplates()
		if err != nil {
			return err
		}
		for _, template := range templates {
			key := template.Kind + "/" + template.Sender
			if template.IsDefault && !template.Shipped && template.Id != before[key] {
				return fmt.Errorf("the default template for %s is %s, which the test made", key, template.Id)
			}
		}
		return nil
	}
}

func testAccDeleteNotificationTemplate(t *testing.T, id string) {
	client := testAccProvider.Meta().(*apiClient.Client)
	if err := client.DeleteNotificationTemplate(id); err != nil {
		t.Fatalf("deleting notification template %s outside Terraform: %s", id, err)
	}
}

// One template for each of the seven cases, created, updated in every field, made the default and
// put back, imported and destroyed.
func TestAccNotificationTemplate(t *testing.T) {
	for _, c := range testTemplateCases {
		c := c
		t.Run(c.kind+"/"+c.sender, func(t *testing.T) {
			name := "turbot_notification_template.test"
			var originalId string
			defaults := testAccKeepNotificationTemplateDefaults(t)
			config := func(title, description, text, isDefault string) string {
				return testAccNotificationTemplateConfig("test", title, description, c.kind, c.sender,
					testAccNotificationTemplateSubject(c.sender, text), testAccNotificationTemplateBody(c.sender, text), isDefault)
			}
			resource.Test(t, resource.TestCase{
				PreCheck:     func() { testAccPreCheck(t) },
				Providers:    testAccProviders,
				CheckDestroy: testAccCheckNotificationTemplateDestroy(defaults),
				Steps: []resource.TestStep{
					{
						Config: config("tf-acc-template", "", "first", ""),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(name, "kind", c.kind),
							resource.TestCheckResourceAttr(name, "sender", c.sender),
							resource.TestCheckResourceAttr(name, "is_default", "false"),
							testAccRememberId(name, &originalId),
						),
					},
					{
						// Every field that can be updated: title, description, subject and body.
						Config: config("tf-acc-template-renamed", "an acceptance template", "second", ""),
						Check: resource.ComposeTestCheckFunc(
							testAccCheckSameId(name, &originalId),
							resource.TestCheckResourceAttr(name, "title", "tf-acc-template-renamed"),
							resource.TestCheckResourceAttr(name, "description", "an acceptance template"),
							resource.TestCheckResourceAttr(name, "body", testAccNotificationTemplateBody(c.sender, "second")),
							resource.TestCheckResourceAttr(name, "subject", testAccNotificationTemplateSubject(c.sender, "second")),
						),
					},
					{
						ResourceName:      name,
						ImportState:       true,
						ImportStateVerify: true,
					},
					{
						Config: config("tf-acc-template-renamed", "an acceptance template", "second", "true"),
						Check: resource.ComposeTestCheckFunc(
							testAccCheckSameId(name, &originalId),
							testAccCheckNotificationTemplateDefault(name, true),
						),
					},
					{
						Config: config("tf-acc-template-renamed", "", "second", ""),
						Check: resource.ComposeTestCheckFunc(
							testAccCheckSameId(name, &originalId),
							testAccCheckNotificationTemplateDefault(name, false),
							resource.TestCheckResourceAttr(name, "description", ""),
						),
					},
					{
						PreConfig: func() { testAccDeleteNotificationTemplate(t, originalId) },
						Config:    config("tf-acc-template-renamed", "", "second", ""),
						Check:     testAccCheckDifferentId(name, &originalId),
					},
					{
						// Destroying the default restores the shipped template first.
						Config: config("tf-acc-template-renamed", "", "second", "true"),
						Check:  testAccCheckNotificationTemplateDefault(name, true),
					},
				},
			})
		})
	}
}

// Kind and sender update in place, the default of a case refuses both, and a shipped template is
// never imported.
func TestAccNotificationTemplateKindAndSender(t *testing.T) {
	name := "turbot_notification_template.test"
	var originalId string
	defaults := testAccKeepNotificationTemplateDefaults(t)
	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckNotificationTemplateDestroy(defaults),
		Steps: []resource.TestStep{
			{
				Config: testAccNotificationTemplateConfig("test", "tf-acc-template-kind", "", "episode", "email", "one", "<p>one</p>", ""),
				Check:  testAccRememberId(name, &originalId),
			},
			{
				Config: testAccNotificationTemplateConfig("test", "tf-acc-template-kind", "", "announcement", "email", "one", "<p>one</p>", ""),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSameId(name, &originalId),
					resource.TestCheckResourceAttr(name, "kind", "announcement"),
				),
			},
			{
				Config: testAccNotificationTemplateConfig("test", "tf-acc-template-kind", "", "announcement", "slack", "", `{"text": "one"}`, ""),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSameId(name, &originalId),
					resource.TestCheckResourceAttr(name, "sender", "slack"),
					resource.TestCheckResourceAttr(name, "subject", ""),
				),
			},
			{
				// A subject on a Slack template, an email template with no subject and a Slack template
				// of a summary kind are each refused at plan.
				Config:      testAccNotificationTemplateConfig("test", "tf-acc-template-kind", "", "announcement", "slack", "subject", `{"text": "one"}`, ""),
				ExpectError: regexp.MustCompile("subject cannot be set on a Slack template"),
			},
			{
				Config:      testAccNotificationTemplateConfig("test", "tf-acc-template-kind", "", "episode", "email", "", "<p>one</p>", ""),
				ExpectError: regexp.MustCompile("subject is required on an email template"),
			},
			{
				Config:      testAccNotificationTemplateConfig("test", "tf-acc-template-kind", "", "accountSummary", "slack", "", `{"text": "one"}`, ""),
				ExpectError: regexp.MustCompile("a Slack template is for the episode and announcement kinds only"),
			},
			{
				// The default of a case keeps its kind and sender: the server refuses, and its words show.
				Config: testAccNotificationTemplateConfig("test", "tf-acc-template-kind", "", "announcement", "slack", "", `{"text": "one"}`, "true"),
				Check:  testAccCheckNotificationTemplateDefault(name, true),
			},
			{
				Config:      testAccNotificationTemplateConfig("test", "tf-acc-template-kind", "", "episode", "slack", "", `{"text": "one"}`, "true"),
				ExpectError: regexp.MustCompile("(?i)default"),
			},
			{
				ResourceName:  name,
				ImportState:   true,
				ImportStateId: "turbot://notificationTemplate/episode/email",
				ExpectError:   regexp.MustCompile("copy its text into a new turbot_notification_template"),
			},
		},
	})
}
