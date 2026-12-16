package turbot

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform/configs/hcl2shim"
	"github.com/hashicorp/terraform/helper/resource"
	"github.com/hashicorp/terraform/helper/schema"
	"github.com/hashicorp/terraform/terraform"
)

// The unit tests of turbot_exemption, on the fake exemption server (exemption_fake_server_test.go).
// The lifecycle tests run Terraform's own test harness offline, so after every apply it plans the
// same configuration again and fails on any change.

const (
	testExemptionName    = "turbot_exemption.test"
	testExemptionFilter  = "resourceId:'tmod:@turbot/turbot#/' level:self"
	testExemptionFilter2 = "tags:tf-acc=none"
	testExemptionReason  = "Known buckets, reviewed by the platform team"
)

func testExemptionConfig(body string) string {
	return "resource \"turbot_exemption\" \"test\" {\n" + body + "\n}\n"
}

// testExemptionBase is the arguments of the first apply: two guardrails, an effect, a reason, filter
// text and an expiry written as a date.
const testExemptionBase = `
	guardrails      = ["guardrail-2", "guardrail-1"]
	effect          = "CHECK"
	reason          = "` + testExemptionReason + `"
	resource_filter = "` + testExemptionFilter + `"
	expires         = "2027-03-31"`

// checkWrites is requireWrites for a harness Check, which returns an error rather than stopping the test.
func (s *fakeExemptionServer) checkWrites(want ...string) error {
	s.mu.Lock()
	for _, request := range s.requests {
		for _, generic := range []string{"createResource", "updateResource", "putResource", "deleteResource"} {
			if strings.Contains(request.Query, generic) {
				s.mu.Unlock()
				return fmt.Errorf("an exemption was written with %s, not its own mutation", generic)
			}
		}
	}
	s.mu.Unlock()
	if got := s.writes(); !reflect.DeepEqual(got, want) && !(len(got) == 0 && len(want) == 0) {
		return fmt.Errorf("writes sent %v, want %v", got, want)
	}
	return nil
}

// checkInput fails unless the first request of the operation sent exactly this input.
func (s *fakeExemptionServer) checkInput(operation string, want map[string]interface{}) error {
	if got := s.inputOf(operation); !jsonEqual(got, want) {
		return fmt.Errorf("%s sent\n%s\nwant\n%s", operation, prettyJSON(got), prettyJSON(want))
	}
	return nil
}

func TestExemptionLifecycle(t *testing.T) {
	server := newFakeExemptionServer()
	server.addPlan(&fakePlan{Id: "plan-7", Kind: "guardrail", Title: "tf-acc-exemption-plan"})
	var id string

	resource.UnitTest(t, resource.TestCase{
		Providers: server.providers(t),
		Steps: []resource.TestStep{
			{
				Config: testExemptionConfig(testExemptionBase),
				Check: resource.ComposeTestCheckFunc(
					func(*terraform.State) error {
						if err := server.checkWrites("CreateExemption"); err != nil {
							return err
						}
						return server.checkInput("CreateExemption", map[string]interface{}{
							"guardrails": []interface{}{"guardrail-1", "guardrail-2"}, "effect": "CHECK", "reason": testExemptionReason,
							"resourceFilter": testExemptionFilter, "expires": "2027-03-31",
						})
					},
					testAccRememberId(testExemptionName, &id),
					resource.TestCheckResourceAttr(testExemptionName, "effect", "CHECK"),
					// The server stores the date as midnight UTC; the configured form stays.
					resource.TestCheckResourceAttr(testExemptionName, "expires", "2027-03-31"),
					// Left out, the title is the reason.
					resource.TestCheckResourceAttr(testExemptionName, "title", testExemptionReason),
					resource.TestCheckResourceAttr(testExemptionName, "guardrails.#", "2"),
					resource.TestCheckResourceAttr(testExemptionName, "notification_plan_id", ""),
				),
			},
			{
				// Every field that can be updated, in one update.
				PreConfig: server.reset,
				Config: testExemptionConfig(`
	guardrails           = ["guardrail-3", "guardrail-1"]
	effect               = "MUTE"
	reason               = "Reviewed again"
	resource_filter      = "` + testExemptionFilter2 + `"
	expires              = "2027-04-01T09:30:00+02:00"
	title                = "tf-acc-exemption"
	description          = "Buckets the platform team owns"
	akas                 = ["tf-acc-exemption-aka"]
	tags                 = { keep = "a", drop = "b" }
	notification_plan_id = "plan-7"`),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSameId(testExemptionName, &id),
					func(*terraform.State) error {
						if err := server.checkWrites("UpdateExemption"); err != nil {
							return err
						}
						return server.checkInput("UpdateExemption", map[string]interface{}{
							"id": id, "guardrails": []interface{}{"guardrail-1", "guardrail-3"}, "effect": "MUTE", "reason": "Reviewed again",
							"resourceFilter": testExemptionFilter2, "expires": "2027-04-01T09:30:00+02:00", "title": "tf-acc-exemption",
							"description": "Buckets the platform team owns", "akas": []interface{}{"tf-acc-exemption-aka"},
							"tags": map[string]interface{}{"keep": "a", "drop": "b"}, "notificationPlanId": "plan-7",
						})
					},
					func(*terraform.State) error {
						if got := server.only(t).Expires; got != "2027-04-01T07:30:00.000Z" {
							return fmt.Errorf("the server holds expires %s", got)
						}
						return nil
					},
					resource.TestCheckResourceAttr(testExemptionName, "expires", "2027-04-01T09:30:00+02:00"),
					resource.TestCheckResourceAttr(testExemptionName, "notification_plan_id", "plan-7"),
				),
			},
			{
				// Filter text to a typed filter: the server copies the filter's text onto the exemption,
				// and resource_filter reads as left out.
				PreConfig: server.reset,
				Config: testExemptionConfig(`
	guardrails           = ["guardrail-3", "guardrail-1"]
	effect               = "ENFORCE_IF_NEW"
	reason               = "Reviewed again"
	resource_filter_id   = "filter-1"
	expires              = "2027-04-01T07:30:00Z"
	title                = "tf-acc-exemption"
	description          = "Buckets the platform team owns"
	akas                 = ["tf-acc-exemption-aka"]
	tags                 = { keep = "a", drop = "b" }
	notification_plan_id = "plan-7"`),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSameId(testExemptionName, &id),
					func(*terraform.State) error {
						if err := server.checkWrites("UpdateExemption"); err != nil {
							return err
						}
						// The same instant written in another zone is no change, so expires is not sent.
						return server.checkInput("UpdateExemption", map[string]interface{}{"id": id, "effect": "ENFORCE_IF_NEW", "resourceFilterId": "filter-1"})
					},
					func(*terraform.State) error {
						if got := server.only(t); got.ResourceFilter != server.filters["filter-1"] || got.Effect != "enforce if new" {
							return fmt.Errorf("the server holds filter %q effect %q", got.ResourceFilter, got.Effect)
						}
						return nil
					},
					resource.TestCheckResourceAttr(testExemptionName, "resource_filter", ""),
					resource.TestCheckResourceAttr(testExemptionName, "resource_filter_id", "filter-1"),
					resource.TestCheckResourceAttr(testExemptionName, "effect", "ENFORCE_IF_NEW"),
				),
			},
			{
				// An import has no configured form of expires to keep, so it holds the server's: the same
				// instant, which the next plan shows as no change.
				ResourceName:            testExemptionName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"expires"},
			},
			{
				// And back to text, with the expiry, description, plan and a tag removed.
				PreConfig: server.reset,
				Config: testExemptionConfig(`
	guardrails      = ["guardrail-3", "guardrail-1"]
	effect          = "ENFORCE_IF_NEW"
	reason          = "Reviewed again"
	resource_filter = "` + testExemptionFilter + `"
	title           = "tf-acc-exemption"
	akas            = ["tf-acc-exemption-aka"]
	tags            = { keep = "a" }`),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSameId(testExemptionName, &id),
					func(*terraform.State) error {
						if err := server.checkWrites("UpdateExemption"); err != nil {
							return err
						}
						return server.checkInput("UpdateExemption", map[string]interface{}{
							"id": id, "resourceFilter": testExemptionFilter, "expires": nil, "description": nil, "notificationPlanId": nil,
							// Tags are merged: the kept tag is sent as it is, and the removed one as null.
							"tags": map[string]interface{}{"keep": "a", "drop": nil},
						})
					},
					func(*terraform.State) error {
						got := server.only(t)
						if got.ResourceFilterId != "" || got.Expires != "" || got.NotificationPlanId != "" || got.Description != "" || !reflect.DeepEqual(got.Tags, map[string]interface{}{"keep": "a"}) {
							return fmt.Errorf("the server holds %#v", got)
						}
						return nil
					},
					resource.TestCheckResourceAttr(testExemptionName, "resource_filter_id", ""),
					resource.TestCheckResourceAttr(testExemptionName, "expires", ""),
				),
			},
			{
				// Removing the title keeps the title the exemption has.
				PreConfig: server.reset,
				Config: testExemptionConfig(`
	guardrails      = ["guardrail-3", "guardrail-1"]
	effect          = "ENFORCE_IF_NEW"
	reason          = "Reviewed again"
	resource_filter = "` + testExemptionFilter + `"
	akas            = ["tf-acc-exemption-aka"]
	tags            = { keep = "a" }`),
				Check: resource.ComposeTestCheckFunc(
					func(*terraform.State) error { return server.checkWrites() },
					resource.TestCheckResourceAttr(testExemptionName, "title", "tf-acc-exemption"),
				),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if got := server.variablesOf("DeleteExemption", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": id}) {
				return fmt.Errorf("the delete sent %#v", got)
			}
			if len(server.exemptions) != 0 {
				return fmt.Errorf("the server still holds %d exemptions", len(server.exemptions))
			}
			return nil
		},
	})
}

// Each effect is sent as configured, read back in the server's words, and shows no change after it is
// applied.
func TestExemptionEachEffectShowsNoChange(t *testing.T) {
	for effect, stored := range fakeExemptionEffects {
		effect, stored := effect, stored
		t.Run(effect, func(t *testing.T) {
			server := newFakeExemptionServer()
			resource.UnitTest(t, resource.TestCase{
				Providers: server.providers(t),
				Steps: []resource.TestStep{{
					Config: testExemptionConfig(strings.Replace(testExemptionBase, `"CHECK"`, `"`+effect+`"`, 1)),
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(testExemptionName, "effect", effect),
						func(*terraform.State) error {
							if sent := server.inputOf("CreateExemption")["effect"]; sent != effect {
								return fmt.Errorf("the create sent effect %v", sent)
							}
							if got := server.only(t).Effect; got != stored {
								return fmt.Errorf("the server holds effect %q, want %q", got, stored)
							}
							return nil
						},
					),
				}},
			})
		})
	}
}

func TestExemptionEffectIsMappedFromTheServersWords(t *testing.T) {
	for server, want := range map[string]string{"check": "CHECK", "mute": "MUTE", "enforce if new": "ENFORCE_IF_NEW", "ENFORCE_IF_NEW": "ENFORCE_IF_NEW"} {
		if got := exemptionEffect(server); got != want {
			t.Errorf("%q maps to %q, want %q", server, got, want)
		}
	}
}

// testExemptionPlanError plans a configuration with a client, as `terraform plan` would, and returns
// what the plan said.
func testExemptionPlanError(t *testing.T, server *fakeExemptionServer, body string) error {
	t.Helper()
	return testExemptionPlanErrorFrom(t, server, nil, body)
}

// testExemptionPlanErrorFrom plans a configuration against an exemption already in state, or a new
// one when state is nil.
func testExemptionPlanErrorFrom(t *testing.T, server *fakeExemptionServer, state *terraform.InstanceState, body string) error {
	t.Helper()
	p := server.providers(t)["turbot"].(*schema.Provider)
	if err := p.Configure(terraform.NewResourceConfigRaw(nil)); err != nil {
		t.Fatal(err)
	}
	info := &terraform.InstanceInfo{Type: exemptionResourceName}
	config := testExemptionRaw(t, body)
	if _, errs := p.ValidateResource(exemptionResourceName, config); len(errs) > 0 {
		return errs[0]
	}
	_, err := p.Diff(info, state, config)
	return err
}

// testExemptionRaw reads the body of a configuration the way the plan tests need it: as a raw map.
func testExemptionRaw(t *testing.T, body string) *terraform.ResourceConfig {
	t.Helper()
	raw := map[string]interface{}{}
	for _, line := range strings.Split(strings.TrimSpace(body), "\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			t.Fatalf("cannot read %q", line)
		}
		key, value := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		switch {
		case value == "[]":
			raw[key] = []interface{}{}
		case strings.HasPrefix(value, "["):
			var list []interface{}
			for _, item := range strings.Split(strings.Trim(value, "[]"), ",") {
				if item = strings.TrimSpace(item); item == "unknown" {
					// An item naming a resource not yet made, such as turbot_guardrail.one.id.
					list = append(list, hcl2shim.UnknownVariableValue)
				} else {
					list = append(list, strings.Trim(item, `"`))
				}
			}
			raw[key] = list
		case value == "unknown":
			// A reference to a resource not yet made, as a plan sees it.
			raw[key] = hcl2shim.UnknownVariableValue
		default:
			raw[key] = strings.Trim(value, `"`)
		}
	}
	return terraform.NewResourceConfigRaw(raw)
}

func TestExemptionIsRefusedAtPlan(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"an effect not in the enum":            {strings.Replace(testExemptionBase, `"CHECK"`, `"EXEMPT"`, 1), "effect must be one of CHECK, MUTE, ENFORCE_IF_NEW"},
		"an effect in lower case":              {strings.Replace(testExemptionBase, `"CHECK"`, `"check"`, 1), "effect must be one of CHECK, MUTE, ENFORCE_IF_NEW"},
		"both filters":                         {testExemptionBase + "\nresource_filter_id = \"filter-1\"", "not both"},
		"text and a typed filter not yet made": {testExemptionBase + "\nresource_filter_id = unknown", "not both"},
		"neither filter":                       {strings.Replace(testExemptionBase, `resource_filter = "`+testExemptionFilter+`"`, `description = "no filter"`, 1), "an exemption needs a resource filter"},
		"a blank filter":                       {strings.Replace(testExemptionBase, testExemptionFilter, "  ", 1), "an exemption needs a resource filter"},
		"no guardrails":                        {strings.Replace(testExemptionBase, `["guardrail-2", "guardrail-1"]`, `[]`, 1), "guardrails needs at least one guardrail. To remove the exemption, destroy it."},
		"guardrails left out":                  {strings.Replace(testExemptionBase, `guardrails      = ["guardrail-2", "guardrail-1"]`, `title = "x"`, 1), "To remove the exemption, destroy it."},
		"a blank reason":                       {strings.Replace(testExemptionBase, testExemptionReason, " ", 1), "reason cannot be blank"},
		"an expiry that is no date":            {strings.Replace(testExemptionBase, "2027-03-31", "next week", 1), "expires must be an ISO 8601 date"},
	} {
		t.Run(name, func(t *testing.T) {
			server := newFakeExemptionServer()

			err := testExemptionPlanError(t, server, c.body)

			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("expected the plan to say %q, got %v", c.want, err)
			}
			server.requireWrites(t)
		})
	}
}

func TestExemptionIsAcceptedAtPlan(t *testing.T) {
	for name, body := range map[string]string{
		"filter text and a date":       testExemptionBase,
		"a typed filter not yet made":  strings.Replace(testExemptionBase, `resource_filter = "`+testExemptionFilter+`"`, `resource_filter_id = unknown`, 1),
		"a typed filter and a time":    strings.Replace(strings.Replace(testExemptionBase, `resource_filter = "`+testExemptionFilter+`"`, `resource_filter_id = "filter-1"`, 1), "2027-03-31", "2027-03-31T17:00:00.5-05:00", 1),
		"no expiry and a notification": strings.Replace(testExemptionBase, `expires         = "2027-03-31"`, `notification_plan_id = "plan-7"`, 1),
		"a guardrail not yet made":     strings.Replace(testExemptionBase, `["guardrail-2", "guardrail-1"]`, `[unknown]`, 1),
		"one guardrail not yet made":   strings.Replace(testExemptionBase, `["guardrail-2", "guardrail-1"]`, `["guardrail-1", unknown]`, 1),
		"guardrails not yet known":     strings.Replace(testExemptionBase, `["guardrail-2", "guardrail-1"]`, `unknown`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := testExemptionPlanError(t, newFakeExemptionServer(), body); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// An update that names a guardrail made in the same apply is planned: the id is not known yet, so the
// set is not yet known to be empty.
func TestExemptionUpdateToAGuardrailNotYetMadeIsAcceptedAtPlan(t *testing.T) {
	d := resourceTurbotExemption().Data(nil)
	d.SetId("exemption-1")
	for key, value := range map[string]interface{}{
		"guardrails":      []interface{}{"guardrail-2", "guardrail-1"},
		"effect":          "CHECK",
		"reason":          testExemptionReason,
		"resource_filter": testExemptionFilter,
		"expires":         "2027-03-31",
	} {
		if err := d.Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	for name, guardrails := range map[string]string{
		"in place of both":   `[unknown]`,
		"beside one of them": `["guardrail-1", unknown]`,
		"as the whole set":   `unknown`,
	} {
		t.Run(name, func(t *testing.T) {
			body := strings.Replace(testExemptionBase, `["guardrail-2", "guardrail-1"]`, guardrails, 1)
			if err := testExemptionPlanErrorFrom(t, newFakeExemptionServer(), d.State(), body); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Guardrails not yet known at plan, such as a list built from resources made in the same apply, can
// turn out empty. The apply refuses them with the plan's message, before it writes anything.
func TestExemptionGuardrailsEmptyAtApplyAreRefused(t *testing.T) {
	d := resourceTurbotExemption().Data(nil)
	for key, value := range map[string]interface{}{
		"guardrails":      []interface{}{},
		"effect":          "CHECK",
		"reason":          testExemptionReason,
		"resource_filter": testExemptionFilter,
	} {
		if err := d.Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkExemptionAtApply(d, nil); err == nil || err.Error() != exemptionNoGuardrailsMessage {
		t.Fatalf("expected the apply to say %q, got %v", exemptionNoGuardrailsMessage, err)
	}
}

// An update to an empty set of guardrails is refused at plan, and nothing is written.
func TestExemptionUpdateToNoGuardrailsIsRefusedAtPlan(t *testing.T) {
	server := newFakeExemptionServer()
	resource.UnitTest(t, resource.TestCase{
		Providers: server.providers(t),
		Steps: []resource.TestStep{
			{Config: testExemptionConfig(testExemptionBase)},
			{
				PreConfig:   server.reset,
				Config:      testExemptionConfig(strings.Replace(testExemptionBase, `["guardrail-2", "guardrail-1"]`, `[]`, 1)),
				ExpectError: regexp.MustCompile(`To remove the exemption, destroy it`),
			},
			{
				Config: testExemptionConfig(testExemptionBase),
				Check:  func(*terraform.State) error { return server.checkWrites() },
			},
		},
	})
}

func TestExemptionReadsEveryPageOfGuardrails(t *testing.T) {
	server := newFakeExemptionServer()
	server.guardrailPageSize = 3
	var guardrails []string
	for i := 1; i <= 7; i++ {
		guardrails = append(guardrails, fmt.Sprintf("guardrail-%d", i))
	}
	server.addExemption(&fakeExemption{Id: "exemption-9", Effect: "check", Reason: "r", Title: "r", ResourceFilter: testExemptionFilter, Guardrails: guardrails})
	d := resourceTurbotExemption().Data(nil)
	d.SetId("exemption-9")

	if err := resourceTurbotExemptionRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t)
	if got := d.Get("guardrails").(*schema.Set).Len(); got != 7 {
		t.Fatalf("read %d guardrails, want 7", got)
	}
	if got := server.count("ReadExemption"); got != 3 {
		t.Fatalf("read %d pages, want 3", got)
	}
	for page, want := range map[int]interface{}{0: nil, 1: "3", 2: "6"} {
		if got := server.variablesOf("ReadExemption", page)["paging"]; got != want {
			t.Errorf("page %d asked with paging %v, want %v", page, got, want)
		}
	}
}

func TestExemptionDeletedOutsideTerraformIsCreatedAgain(t *testing.T) {
	server := newFakeExemptionServer()
	var id string
	resource.UnitTest(t, resource.TestCase{
		Providers: server.providers(t),
		Steps: []resource.TestStep{
			{
				Config: testExemptionConfig(testExemptionBase),
				Check:  testAccRememberId(testExemptionName, &id),
			},
			{
				PreConfig: func() {
					server.mu.Lock()
					delete(server.exemptions, id)
					server.mu.Unlock()
					server.reset()
				},
				Config: testExemptionConfig(testExemptionBase),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckDifferentId(testExemptionName, &id),
					func(*terraform.State) error { return server.checkWrites("CreateExemption") },
				),
			},
		},
	})
}

func TestExemptionReadGoneRemovesItFromState(t *testing.T) {
	server := newFakeExemptionServer()
	d := resourceTurbotExemption().Data(nil)
	d.SetId("exemption-404")

	if err := resourceTurbotExemptionRead(d, server.client(t)); err != nil {
		t.Fatalf("a missing exemption is not a refresh error: %s", err)
	}
	if d.Id() != "" {
		t.Fatalf("a deleted exemption must drop from state, id is %q", d.Id())
	}
	if got := server.variablesOf("ReadExemption", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": "exemption-404"}) {
		t.Fatalf("the read sent %#v", got)
	}
}

func TestExemptionFailedReadKeepsItInState(t *testing.T) {
	server := newFakeExemptionServer()
	server.exemptionReadError = "Forbidden: Insufficient permissions"
	d := resourceTurbotExemption().Data(nil)
	d.SetId("exemption-1")

	err := resourceTurbotExemptionRead(d, server.client(t))

	if err == nil || !strings.Contains(err.Error(), "Insufficient permissions") {
		t.Fatalf("expected the read error to fail the refresh, got %v", err)
	}
	if d.Id() != "exemption-1" {
		t.Fatalf("a failed read must keep the exemption in state, id is %q", d.Id())
	}
}

func TestExemptionDeleteOfOneAlreadyGoneSucceeds(t *testing.T) {
	server := newFakeExemptionServer()
	d := resourceTurbotExemption().Data(nil)
	d.SetId("exemption-404")

	if err := resourceTurbotExemptionDelete(d, server.client(t)); err != nil {
		t.Fatalf("destroying an exemption that is already gone must succeed, got %s", err)
	}

	server.requireWrites(t, "DeleteExemption")
	if d.Id() != "" {
		t.Fatalf("id is %q", d.Id())
	}
}

func TestExemptionDeleteRefusedSaysSoInTheServersWords(t *testing.T) {
	server := newFakeExemptionServer()
	server.deleteRefusal = "Forbidden: you cannot delete this exemption"
	server.addExemption(&fakeExemption{Id: "exemption-1", Effect: "check", Reason: "r", ResourceFilter: testExemptionFilter, Guardrails: []string{"guardrail-1"}})
	d := resourceTurbotExemption().Data(nil)
	d.SetId("exemption-1")

	err := resourceTurbotExemptionDelete(d, server.client(t))

	if err == nil || !strings.Contains(err.Error(), "you cannot delete this exemption") {
		t.Fatalf("expected the server's refusal, got %v", err)
	}
	if d.Id() != "exemption-1" {
		t.Fatal("a refused delete keeps the exemption in state")
	}
}

func TestExemptionImport(t *testing.T) {
	server := newFakeExemptionServer()
	server.addExemption(&fakeExemption{Id: "exemption-1", Title: "t", Effect: "enforce if new", Reason: "r", ResourceFilterId: "filter-2",
		ResourceFilter: server.filters["filter-2"], Expires: "2027-03-31T00:00:00.000Z", NotificationPlanId: "builtin-guardrail",
		Akas: []string{"aka-1"}, Tags: map[string]interface{}{"a": "b"}, Guardrails: []string{"guardrail-2", "guardrail-1"}})
	d := resourceTurbotExemption().Data(nil)
	d.SetId("exemption-1")

	imported, err := resourceTurbotExemptionImport(d, server.client(t))

	if err != nil {
		t.Fatal(err)
	}
	server.requireWrites(t)
	got := imported[0]
	for key, want := range map[string]interface{}{"effect": "ENFORCE_IF_NEW", "reason": "r", "title": "t", "resource_filter": "", "resource_filter_id": "filter-2",
		"expires": "2027-03-31T00:00:00.000Z", "notification_plan_id": "builtin-guardrail", "tags.a": "b", "akas.0": "aka-1"} {
		if value := got.Get(key); value != want {
			t.Errorf("%s: got %#v, want %#v", key, value, want)
		}
	}
	if list := got.Get("guardrails").(*schema.Set).List(); len(list) != 2 {
		t.Errorf("guardrails: %v", list)
	}
}

func TestExemptionImportOfAMissingOneFails(t *testing.T) {
	server := newFakeExemptionServer()
	d := resourceTurbotExemption().Data(nil)
	d.SetId("exemption-404")

	_, err := resourceTurbotExemptionImport(d, server.client(t))

	if err == nil || !strings.Contains(err.Error(), "exemption exemption-404 not found") {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestExemptionNotificationPlanIsRefusedAtPlanOnAnOldServer(t *testing.T) {
	server := newFakeExemptionServer()
	server.supported = false
	server.version = "5.61.0"

	err := testExemptionPlanError(t, server, testExemptionBase+"\nnotification_plan_id = \"plan-7\"")

	want := "notification_plan_id on turbot_exemption needs Guardrails 5.63 or later. This workspace runs 5.61.0"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("expected %q, got %v", want, err)
	}
	server.requireWrites(t)
}

func TestExemptionNotificationPlanIsRefusedAtPlanWhileThePreviewIsOff(t *testing.T) {
	server := newFakeExemptionServer()
	server.previewOn = false

	err := testExemptionPlanError(t, server, testExemptionBase+"\nnotification_plan_id = \"plan-7\"")

	if err == nil || !strings.Contains(err.Error(), "Notifications preview, which is off") {
		t.Fatalf("expected the preview refusal, got %v", err)
	}
	server.requireWrites(t)
}

// Guardrails 5.61 has exemptions but no notification plans: an exemption without notification_plan_id
// is made, updated, imported and destroyed there, and the provider asks nothing about plans.
func TestExemptionWithoutANotificationPlanWorksOnGuardrails561(t *testing.T) {
	server := newFakeExemptionServer()
	server.supported = false
	server.version = "5.61.0"
	resource.UnitTest(t, resource.TestCase{
		Providers: server.providers(t),
		Steps: []resource.TestStep{
			{
				Config: testExemptionConfig(testExemptionBase),
				Check:  func(*terraform.State) error { return server.checkWrites("CreateExemption") },
			},
			{
				Config: testExemptionConfig(strings.Replace(testExemptionBase, `"CHECK"`, `"MUTE"`, 1) + "\ndescription = \"on 5.61\""),
				Check:  resource.TestCheckResourceAttr(testExemptionName, "effect", "MUTE"),
			},
			{
				// An import has no configured form of expires to keep, so it holds the server's: the same
				// instant, which the next plan shows as no change.
				ResourceName:            testExemptionName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"expires"},
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if err := server.checkWrites("CreateExemption", "UpdateExemption", "DeleteExemption"); err != nil {
				return err
			}
			for _, question := range []string{"InputFields", "FeatureFlag"} {
				if got := server.count(question); got != 0 {
					return fmt.Errorf("asked %s %d times, for an exemption that names no plan", question, got)
				}
			}
			return nil
		},
	})
}

// The built-in guardrail plan named by its aka reads back as its id; the aka stays, so there is no change.
func TestExemptionNotificationPlanByAkaShowsNoChange(t *testing.T) {
	server := newFakeExemptionServer()
	resource.UnitTest(t, resource.TestCase{
		Providers: server.providers(t),
		Steps: []resource.TestStep{{
			Config: testExemptionConfig(testExemptionBase + "\nnotification_plan_id = \"turbot://notificationPlan/guardrail\""),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(testExemptionName, "notification_plan_id", "turbot://notificationPlan/guardrail"),
				func(*terraform.State) error {
					if got := server.only(t).NotificationPlanId; got != "builtin-guardrail" {
						return fmt.Errorf("the server holds plan %q", got)
					}
					return nil
				},
			),
		}},
	})
}

func TestExemptionExpiryIsComparedAsAnInstant(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"2027-03-31", "2027-03-31T00:00:00.000Z", true},
		{"2027-03-31T12:00:00+02:00", "2027-03-31T10:00:00.000Z", true},
		{"2027-03-31T10:00:00", "2027-03-31T10:00:00.000Z", true},
		{"2027-03-31T12:00:00+02:00", "2027-03-31T10:00:00", true},
		{"2027-03-31T10:00:00", "2027-03-31T11:00:00.000Z", false},
		{"2027-03-31", "2027-03-31T00:00:01.000Z", false},
		{"2027-03-31", "2027-04-01", false},
		{"next week", "next week", true},
		{"next week", "2027-03-31", false},
	} {
		if got := sameExemptionExpiry(c.a, c.b); got != c.same {
			t.Errorf("%q and %q: same %v, want %v", c.a, c.b, got, c.same)
		}
	}
	if got := exemptionExpiresText("2027-03-31T00:00:00.000Z", "2027-03-31"); got != "2027-03-31" {
		t.Errorf("the configured form must stay, got %q", got)
	}
	if got := exemptionExpiresText("2027-04-30T00:00:00.000Z", "2027-03-31"); got != "2027-04-30T00:00:00.000Z" {
		t.Errorf("a different instant is the server's, got %q", got)
	}
	if got := exemptionExpiresText("", "2027-03-31"); got != "" {
		t.Errorf("no expiry on the server reads as none, got %q", got)
	}
}
