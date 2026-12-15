package turbot

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/hashicorp/terraform/terraform"
	"github.com/turbot/terraform-provider-turbot/apiClient"
)

// testTemplateCases are the seven cases a template can be written for: email takes every kind and
// Slack takes two.
var testTemplateCases = []struct{ kind, sender string }{
	{"episode", "email"}, {"announcement", "email"}, {"batchedMessages", "email"}, {"accountSummary", "email"}, {"adminSummary", "email"},
	{"episode", "slack"}, {"announcement", "slack"},
}

func testTemplateRaw(extra map[string]interface{}) map[string]interface{} {
	raw := map[string]interface{}{"title": "tf-acc-template", "kind": "episode", "sender": "email", "subject": "{{ title }}", "body": "<p>{{ title }}</p>"}
	for key, value := range extra {
		raw[key] = value
	}
	return raw
}

func testSlackTemplateRaw(extra map[string]interface{}) map[string]interface{} {
	raw := testTemplateRaw(map[string]interface{}{"sender": "slack", "body": `{"text":"{{ title }}"}`})
	delete(raw, "subject")
	for key, value := range extra {
		raw[key] = value
	}
	return raw
}

func testTemplateDiff(t *testing.T, client *apiClient.Client, oldRaw, newRaw map[string]interface{}) (*terraform.InstanceDiff, error) {
	t.Helper()
	r := resourceTurbotNotificationTemplate()
	var state *terraform.InstanceState
	if oldRaw != nil {
		old := schema.TestResourceDataRaw(t, r.Schema, oldRaw)
		old.SetId("template-1")
		state = old.State()
	}
	var meta interface{}
	if client != nil {
		meta = client
	}
	return r.Diff(state, terraform.NewResourceConfigRaw(newRaw), meta)
}

func TestNotificationTemplateCreateForEachOfTheSevenCases(t *testing.T) {
	if len(testTemplateCases) != 7 {
		t.Fatal("there are seven cases")
	}
	for _, c := range testTemplateCases {
		t.Run(c.kind+"/"+c.sender, func(t *testing.T) {
			server := newFakeNotificationServer()
			raw := testTemplateRaw(map[string]interface{}{"kind": c.kind, "sender": c.sender})
			if c.sender == "slack" {
				raw = testSlackTemplateRaw(map[string]interface{}{"kind": c.kind})
			}
			d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, raw)

			if err := resourceTurbotNotificationTemplateCreate(d, server.client(t)); err != nil {
				t.Fatal(err)
			}

			server.requireWrites(t, "CreateNotificationTemplate")
			want := map[string]interface{}{"title": "tf-acc-template", "kind": c.kind, "sender": c.sender, "body": raw["body"]}
			if c.sender == "email" {
				want["subject"] = "{{ title }}"
			}
			if got := server.inputOf("CreateNotificationTemplate"); !reflect.DeepEqual(got, want) {
				t.Fatalf("the create sent %#v, want %#v", got, want)
			}
			if d.Id() != "template-1" || d.Get("kind") != c.kind || d.Get("sender") != c.sender {
				t.Fatalf("state: id %q kind %v sender %v", d.Id(), d.Get("kind"), d.Get("sender"))
			}
			if _, copied := server.inputOf("CreateNotificationTemplate")["copiedFrom"]; copied {
				t.Fatal("copiedFrom is not an argument")
			}
		})
	}
}

func TestNotificationTemplateCreateSendsTheDescription(t *testing.T) {
	server := newFakeNotificationServer()
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, testTemplateRaw(map[string]interface{}{"description": "Sent on each episode"}))

	if err := resourceTurbotNotificationTemplateCreate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	if got := server.inputOf("CreateNotificationTemplate")["description"]; got != "Sent on each episode" {
		t.Fatalf("description: %v", got)
	}
}

func TestNotificationTemplateCreateAsDefault(t *testing.T) {
	server := newFakeNotificationServer()
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, testTemplateRaw(map[string]interface{}{"is_default": true}))

	if err := resourceTurbotNotificationTemplateCreate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t, "CreateNotificationTemplate", "MakeNotificationTemplateDefault")
	if got := server.variablesOf("MakeNotificationTemplateDefault", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": "template-1"}) {
		t.Fatalf("make default sent %#v", got)
	}
	if !server.templates["template-1"].IsDefault || server.templates["shipped-episode-email"].IsDefault {
		t.Fatal("the template is the default of episode by email, and the shipped one no longer is")
	}
	if !server.templates["shipped-episode-slack"].IsDefault || !server.templates["shipped-announcement-email"].IsDefault {
		t.Fatal("the default of another case must not move")
	}
	if !d.Get("is_default").(bool) {
		t.Fatal("is_default reads back true")
	}
}

func TestNotificationTemplateReadSetsState(t *testing.T) {
	server := newFakeNotificationServer()
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "t", Description: "d", Kind: "announcement", Sender: "email", Subject: ptr("s"), Body: ptr("b"), IsDefault: true})
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, map[string]interface{}{})
	d.SetId("template-1")

	if err := resourceTurbotNotificationTemplateRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t)
	if got := server.variablesOf("ReadNotificationTemplate", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": "template-1"}) {
		t.Fatalf("the read sent %#v", got)
	}
	for key, want := range map[string]interface{}{"title": "t", "description": "d", "kind": "announcement", "sender": "email", "subject": "s", "body": "b", "is_default": true} {
		if got := d.Get(key); got != want {
			t.Errorf("%s: got %#v, want %#v", key, got, want)
		}
	}
}

// A caller who may not read templates is answered null for the subject and body: state keeps its text.
func TestNotificationTemplateReadWithoutPermissionKeepsTheText(t *testing.T) {
	server := newFakeNotificationServer()
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "renamed", Kind: "episode", Sender: "email"})
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, testTemplateRaw(nil))
	d.SetId("template-1")

	if err := resourceTurbotNotificationTemplateRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	if d.Get("title") != "renamed" || d.Get("subject") != "{{ title }}" || d.Get("body") != "<p>{{ title }}</p>" {
		t.Fatalf("title %q subject %q body %q", d.Get("title"), d.Get("subject"), d.Get("body"))
	}
}

func TestNotificationTemplateReadGoneRemovesItFromState(t *testing.T) {
	server := newFakeNotificationServer()
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, testTemplateRaw(nil))
	d.SetId("template-9")

	if err := resourceTurbotNotificationTemplateRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	if d.Id() != "" {
		t.Fatalf("a template deleted outside Terraform is dropped from state, so it is planned for creation, got %q", d.Id())
	}
}

func TestNotificationTemplateFailedReadKeepsItInState(t *testing.T) {
	server := newFakeNotificationServer()
	server.readError = "Not Found: the look of a gone template"
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, testTemplateRaw(nil))
	d.SetId("template-1")

	if err := resourceTurbotNotificationTemplateRead(d, server.client(t)); err == nil {
		t.Fatal("expected the failure")
	}

	if d.Id() != "template-1" {
		t.Fatalf("a failed read never drops a template from state, got %q", d.Id())
	}
}

func TestNotificationTemplateUpdateSendsOnlyWhatChanged(t *testing.T) {
	server := newFakeNotificationServer()
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "tf-acc-template", Kind: "episode", Sender: "email", Subject: ptr("{{ title }}"), Body: ptr("<p>{{ title }}</p>")})
	d := testResourceUpdateData(t, resourceTurbotNotificationTemplate(), "template-1", testTemplateRaw(nil),
		testTemplateRaw(map[string]interface{}{"title": "renamed", "subject": "New: {{ title }}", "body": "<b>x</b>", "description": "about"}))

	if err := resourceTurbotNotificationTemplateUpdate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t, "UpdateNotificationTemplate")
	want := map[string]interface{}{"id": "template-1", "title": "renamed", "subject": "New: {{ title }}", "body": "<b>x</b>", "description": "about"}
	if got := server.inputOf("UpdateNotificationTemplate"); !reflect.DeepEqual(got, want) {
		t.Fatalf("the update sent %#v, want %#v", got, want)
	}
}

func TestNotificationTemplateUpdateRemovedDescriptionSendsNull(t *testing.T) {
	server := newFakeNotificationServer()
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "tf-acc-template", Description: "old", Kind: "episode", Sender: "email", Subject: ptr("{{ title }}"), Body: ptr("<p>{{ title }}</p>")})
	d := testResourceUpdateData(t, resourceTurbotNotificationTemplate(), "template-1", testTemplateRaw(map[string]interface{}{"description": "old"}), testTemplateRaw(nil))

	if err := resourceTurbotNotificationTemplateUpdate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	got := server.inputOf("UpdateNotificationTemplate")
	if v, ok := got["description"]; !ok || v != nil || len(got) != 2 {
		t.Fatalf("removing the description must send null, nothing else, got %#v", got)
	}
}

// Kind and sender change in place, as the console's edit does.
func TestNotificationTemplateKindAndSenderChangeInPlace(t *testing.T) {
	for name, c := range map[string]struct {
		oldRaw, newRaw map[string]interface{}
		want           map[string]interface{}
	}{
		"kind": {testTemplateRaw(nil), testTemplateRaw(map[string]interface{}{"kind": "announcement"}), map[string]interface{}{"id": "template-1", "kind": "announcement"}},
		"email to slack": {testTemplateRaw(nil), testSlackTemplateRaw(nil),
			map[string]interface{}{"id": "template-1", "sender": "slack", "body": `{"text":"{{ title }}"}`}},
		"slack to email": {testSlackTemplateRaw(nil), testTemplateRaw(nil),
			map[string]interface{}{"id": "template-1", "sender": "email", "subject": "{{ title }}", "body": "<p>{{ title }}</p>"}},
	} {
		t.Run(name, func(t *testing.T) {
			diff, err := testTemplateDiff(t, nil, c.oldRaw, c.newRaw)
			if err != nil || diff == nil || diff.Empty() || diff.RequiresNew() {
				t.Fatalf("expected an update in place, got %v, %v", diff, err)
			}
			server := newFakeNotificationServer()
			oldKind, oldSender := c.oldRaw["kind"].(string), c.oldRaw["sender"].(string)
			server.addTemplate(&fakeTemplate{Id: "template-1", Title: "tf-acc-template", Kind: oldKind, Sender: oldSender, Body: ptr("x")})
			d := testResourceUpdateData(t, resourceTurbotNotificationTemplate(), "template-1", c.oldRaw, c.newRaw)

			if err := resourceTurbotNotificationTemplateUpdate(d, server.client(t)); err != nil {
				t.Fatal(err)
			}

			server.requireWrites(t, "UpdateNotificationTemplate")
			if got := server.inputOf("UpdateNotificationTemplate"); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("the update sent %#v, want %#v", got, c.want)
			}
		})
	}
}

// The server refuses a change of kind on the default of a case, and the provider shows that refusal.
func TestNotificationTemplateKindChangeOnADefaultShowsTheRefusal(t *testing.T) {
	server := newFakeNotificationServer()
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "tf-acc-template", Kind: "episode", Sender: "email", Body: ptr("b"), Subject: ptr("s"), IsDefault: true})
	d := testResourceUpdateData(t, resourceTurbotNotificationTemplate(), "template-1", testTemplateRaw(map[string]interface{}{"is_default": true}),
		testTemplateRaw(map[string]interface{}{"is_default": true, "kind": "announcement"}))

	err := resourceTurbotNotificationTemplateUpdate(d, server.client(t))

	if err == nil || !strings.Contains(err.Error(), "The default template of a case keeps its kind and sender") {
		t.Fatalf("expected the server's refusal, got %v", err)
	}
}

func TestNotificationTemplateMakeDefaultAndUndoIt(t *testing.T) {
	server := newFakeNotificationServer()
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "tf-acc-template", Kind: "episode", Sender: "slack", Body: ptr("b")})
	client := server.client(t)
	r := resourceTurbotNotificationTemplate()
	base := testSlackTemplateRaw(nil)
	withDefault := testSlackTemplateRaw(map[string]interface{}{"is_default": true})

	on := testResourceUpdateData(t, r, "template-1", base, withDefault)
	if err := resourceTurbotNotificationTemplateUpdate(on, client); err != nil {
		t.Fatal(err)
	}
	server.requireWrites(t, "MakeNotificationTemplateDefault")
	if got := server.variablesOf("MakeNotificationTemplateDefault", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": "template-1"}) {
		t.Fatalf("make default sent %#v", got)
	}
	if !server.templates["template-1"].IsDefault || server.templates["shipped-episode-slack"].IsDefault {
		t.Fatal("the template is the default for episode on Slack")
	}

	server.reset()
	off := testResourceUpdateData(t, r, "template-1", withDefault, base)
	if err := resourceTurbotNotificationTemplateUpdate(off, client); err != nil {
		t.Fatal(err)
	}
	server.requireWrites(t, "MakeNotificationTemplateDefault")
	if got := server.variablesOf("MakeNotificationTemplateDefault", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": "turbot://notificationTemplate/episode/slack"}) {
		t.Fatalf("make default sent %#v", got)
	}
	if server.templates["template-1"].IsDefault || !server.templates["shipped-episode-slack"].IsDefault {
		t.Fatal("the shipped template is the default again")
	}
}

func TestNotificationTemplateRemovedDefaultLeavesAnotherDefaultAlone(t *testing.T) {
	server := newFakeNotificationServer()
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "mine", Kind: "episode", Sender: "email", Body: ptr("b")})
	server.addTemplate(&fakeTemplate{Id: "template-2", Title: "theirs", Kind: "episode", Sender: "email", Body: ptr("b")})
	client := server.client(t)
	if err := client.MakeNotificationTemplateDefault("template-2"); err != nil {
		t.Fatal(err)
	}
	server.reset()
	d := testResourceUpdateData(t, resourceTurbotNotificationTemplate(), "template-1", testTemplateRaw(map[string]interface{}{"is_default": true}), testTemplateRaw(nil))

	if err := resourceTurbotNotificationTemplateUpdate(d, client); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t)
	if !server.templates["template-2"].IsDefault {
		t.Fatal("another template's default stands")
	}
}

func TestNotificationTemplateDeleteOfTheDefaultRestoresTheShippedOneFirst(t *testing.T) {
	server := newFakeNotificationServer()
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "tf-acc-template", Kind: "accountSummary", Sender: "email", Body: ptr("b")})
	client := server.client(t)
	if err := client.MakeNotificationTemplateDefault("template-1"); err != nil {
		t.Fatal(err)
	}
	server.reset()
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, testTemplateRaw(map[string]interface{}{"kind": "accountSummary"}))
	d.SetId("template-1")

	if err := resourceTurbotNotificationTemplateDelete(d, client); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t, "MakeNotificationTemplateDefault", "DeleteNotificationTemplate")
	if got := server.variablesOf("MakeNotificationTemplateDefault", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": "turbot://notificationTemplate/accountSummary/email"}) {
		t.Fatalf("make default sent %#v", got)
	}
	if got := server.variablesOf("DeleteNotificationTemplate", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": "template-1"}) {
		t.Fatalf("delete sent %#v", got)
	}
	if d.Id() != "" || server.templates["template-1"] != nil || !server.templates["shipped-accountSummary-email"].IsDefault {
		t.Fatal("the template is gone and the shipped template is the default")
	}
}

func TestNotificationTemplateDeleteOfOneThatIsNotTheDefaultOnlyDeletes(t *testing.T) {
	server := newFakeNotificationServer()
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "tf-acc-template", Kind: "episode", Sender: "email", Body: ptr("b")})
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, testTemplateRaw(nil))
	d.SetId("template-1")

	if err := resourceTurbotNotificationTemplateDelete(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t, "DeleteNotificationTemplate")
}

func TestNotificationTemplateDeleteOfOneAlreadyGoneSucceeds(t *testing.T) {
	server := newFakeNotificationServer()
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, testTemplateRaw(nil))
	d.SetId("template-9")

	if err := resourceTurbotNotificationTemplateDelete(d, server.client(t)); err != nil {
		t.Fatal(err)
	}
	if err := server.client(t).DeleteNotificationTemplate("template-9"); err != nil {
		t.Fatalf("a template already gone counts as deleted: %s", err)
	}
}

func TestNotificationTemplateDeleteOfAShippedTemplateIsRefusedInTheServersWords(t *testing.T) {
	server := newFakeNotificationServer()
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, testTemplateRaw(nil))
	d.SetId("shipped-episode-email")

	err := resourceTurbotNotificationTemplateDelete(d, server.client(t))

	if err == nil || !strings.Contains(err.Error(), "A shipped notification template cannot be deleted") {
		t.Fatalf("got %v", err)
	}
	if d.Id() == "" {
		t.Fatal("a refused delete keeps the template in state")
	}
	server.requireWrites(t, "DeleteNotificationTemplate")
}

func TestNotificationTemplateImport(t *testing.T) {
	server := newFakeNotificationServer()
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "tf-acc-template", Kind: "episode", Sender: "email", Subject: ptr("{{ title }}"), Body: ptr("<p>{{ title }}</p>")})
	r := resourceTurbotNotificationTemplate()
	d := r.Data(nil)
	d.SetId("template-1")

	imported, err := resourceTurbotNotificationTemplateImport(d, server.client(t))

	if err != nil {
		t.Fatal(err)
	}
	server.requireWrites(t)
	diff, err := r.Diff(imported[0].State(), terraform.NewResourceConfigRaw(testTemplateRaw(nil)), nil)
	if err != nil {
		t.Fatal(err)
	}
	if diff != nil && !diff.Empty() {
		t.Fatalf("an import then a plan shows no change, got %v", diff)
	}
}

func TestNotificationTemplateImportOfAShippedTemplateIsRefused(t *testing.T) {
	for _, id := range []string{"shipped-episode-email", "turbot://notificationTemplate/episode/slack"} {
		t.Run(id, func(t *testing.T) {
			server := newFakeNotificationServer()
			d := resourceTurbotNotificationTemplate().Data(nil)
			d.SetId(id)

			_, err := resourceTurbotNotificationTemplateImport(d, server.client(t))

			if err == nil || !strings.Contains(err.Error(), "shipped") || !strings.Contains(err.Error(), "copy its text into a new turbot_notification_template") {
				t.Fatalf("expected a refusal that says to copy it, got %v", err)
			}
		})
	}
}

func TestNotificationTemplateImportOfAMissingTemplateFails(t *testing.T) {
	server := newFakeNotificationServer()
	d := resourceTurbotNotificationTemplate().Data(nil)
	d.SetId("template-9")

	if _, err := resourceTurbotNotificationTemplateImport(d, server.client(t)); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("got %v", err)
	}
}

func TestNotificationTemplateIsRefusedAtPlanForTheseCombinations(t *testing.T) {
	server := newFakeNotificationServer()
	cases := map[string]struct {
		raw     map[string]interface{}
		message string
	}{
		"a subject on a Slack template":                {testSlackTemplateRaw(map[string]interface{}{"subject": "hello"}), "subject cannot be set on a Slack template"},
		"an email template with no subject":            {testTemplateRaw(map[string]interface{}{"subject": ""}), "subject is required on an email template"},
		"an email template with a blank subject":       {testTemplateRaw(map[string]interface{}{"subject": "  "}), "subject is required on an email template"},
		"a Slack template of the accountSummary kind":  {testSlackTemplateRaw(map[string]interface{}{"kind": "accountSummary"}), "a Slack template is for the episode and announcement kinds only"},
		"a Slack template of the adminSummary kind":    {testSlackTemplateRaw(map[string]interface{}{"kind": "adminSummary"}), "a Slack template is for the episode and announcement kinds only"},
		"a Slack template of the batchedMessages kind": {testSlackTemplateRaw(map[string]interface{}{"kind": "batchedMessages"}), "a Slack template is for the episode and announcement kinds only"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			for _, client := range []*apiClient.Client{nil, server.client(t)} {
				_, err := testTemplateDiff(t, client, nil, c.raw)

				if err == nil || !strings.Contains(err.Error(), c.message) {
					t.Fatalf("got %v, want %q", err, c.message)
				}
			}
		})
	}
}

func TestNotificationTemplateIsAcceptedAtPlanForEachOfTheSevenCases(t *testing.T) {
	for _, c := range testTemplateCases {
		raw := testTemplateRaw(map[string]interface{}{"kind": c.kind})
		if c.sender == "slack" {
			raw = testSlackTemplateRaw(map[string]interface{}{"kind": c.kind})
		}
		if _, err := testTemplateDiff(t, nil, nil, raw); err != nil {
			t.Errorf("%s by %s: %s", c.kind, c.sender, err)
		}
	}
}

func TestNotificationTemplateFieldsAreCheckedAtPlan(t *testing.T) {
	cases := map[string]struct {
		raw     map[string]interface{}
		message string
	}{
		"an unknown kind":     {testTemplateRaw(map[string]interface{}{"kind": "weekly"}), "kind must be one of episode, announcement, batchedMessages, accountSummary, adminSummary"},
		"an unknown sender":   {testTemplateRaw(map[string]interface{}{"sender": "sms"}), "sender must be one of email, slack"},
		"a title of 65":       {testTemplateRaw(map[string]interface{}{"title": strings.Repeat("a", 65)}), "at most 64"},
		"a long description":  {testTemplateRaw(map[string]interface{}{"description": strings.Repeat("d", 1025)}), "at most 1024"},
		"a body left out":     {map[string]interface{}{"title": "t", "kind": "episode", "sender": "email", "subject": "s"}, "body"},
		"a title of 64":       {testTemplateRaw(map[string]interface{}{"title": strings.Repeat("a", 64)}), ""},
		"a description of 1k": {testTemplateRaw(map[string]interface{}{"description": strings.Repeat("d", 1024)}), ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, errs := resourceTurbotNotificationTemplate().Validate(terraform.NewResourceConfigRaw(c.raw))

			if c.message == "" && len(errs) != 0 {
				t.Fatalf("unexpected errors: %v", errs)
			}
			if c.message != "" && (len(errs) == 0 || !strings.Contains(errs[0].Error(), c.message)) {
				t.Fatalf("expected an error with %q, got %v", c.message, errs)
			}
		})
	}
}

func TestNotificationTemplateRefusedOnAServerWithoutTemplates(t *testing.T) {
	server := newFakeNotificationServer()
	server.supported = false
	server.version = "5.61.2"
	client := server.client(t)

	_, planErr := testTemplateDiff(t, client, nil, testTemplateRaw(nil))
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, testTemplateRaw(nil))
	applyErr := resourceTurbotNotificationTemplateCreate(d, client)

	for name, err := range map[string]error{"plan": planErr, "apply": applyErr} {
		want := "turbot_notification_template needs Guardrails 5.63 or later. This workspace runs 5.61.2, whose API has no notification templates."
		if err == nil || err.Error() != want {
			t.Fatalf("%s: got %v, want %q", name, err, want)
		}
	}
	server.requireWrites(t)
}

func TestNotificationTemplateRefusedWhileThePreviewIsOff(t *testing.T) {
	server := newFakeNotificationServer()
	server.previewOn = false
	client := server.client(t)

	_, planErr := testTemplateDiff(t, client, nil, testTemplateRaw(nil))
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, testTemplateRaw(nil))
	applyErr := resourceTurbotNotificationTemplateCreate(d, client)

	for name, err := range map[string]error{"plan": planErr, "apply": applyErr} {
		if err == nil || err.Error() != apiClient.NotificationsPreviewOffMessage {
			t.Fatalf("%s: got %v", name, err)
		}
	}
	server.requireWrites(t)
}

func TestNotificationTemplateDataSourceFindsByIdByAkaAndByTitle(t *testing.T) {
	server := newFakeNotificationServer()
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "Mine", Kind: "episode", Sender: "email", Subject: ptr("s"), Body: ptr("b"), Akas: []string{"mine"}})
	server.addTemplate(&fakeTemplate{Id: "template-2", Title: "Mine", Kind: "episode", Sender: "slack", Body: ptr("{}")})
	client := server.client(t)
	cases := map[string]struct {
		raw    map[string]interface{}
		wantId string
	}{
		"id":                       {map[string]interface{}{"id": "template-1"}, "template-1"},
		"aka":                      {map[string]interface{}{"id": "mine"}, "template-1"},
		"shipped aka":              {map[string]interface{}{"id": "turbot://notificationTemplate/episode/slack"}, "shipped-episode-slack"},
		"title narrowed by sender": {map[string]interface{}{"title": "Mine", "sender": "slack"}, "template-2"},
		"title narrowed by both":   {map[string]interface{}{"title": "Mine", "kind": "episode", "sender": "email"}, "template-1"},
		"a title that is alone":    {map[string]interface{}{"title": "Shipped adminSummary email"}, "shipped-adminSummary-email"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, dataSourceTurbotNotificationTemplate().Schema, c.raw)

			if err := dataSourceTurbotNotificationTemplateRead(d, client); err != nil {
				t.Fatal(err)
			}

			if d.Id() != c.wantId {
				t.Fatalf("found %q, want %q", d.Id(), c.wantId)
			}
		})
	}
	server.requireWrites(t)
}

func TestNotificationTemplateDataSourceExportsEveryAttribute(t *testing.T) {
	server := newFakeNotificationServer()
	d := schema.TestResourceDataRaw(t, dataSourceTurbotNotificationTemplate().Schema, map[string]interface{}{"id": "turbot://notificationTemplate/episode/email"})

	if err := dataSourceTurbotNotificationTemplateRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	want := map[string]interface{}{"title": "Shipped episode email", "kind": "episode", "sender": "email", "subject": "shipped subject", "body": "shipped body", "is_default": true, "shipped": true, "description": ""}
	for key, value := range want {
		if got := d.Get(key); got != value {
			t.Errorf("%s: got %#v, want %#v", key, got, value)
		}
	}
	if got := d.Get("akas").([]interface{}); !reflect.DeepEqual(got, []interface{}{"turbot://notificationTemplate/episode/email"}) {
		t.Errorf("akas: %v", got)
	}
}

func TestNotificationTemplateDataSourceSaysHowManyMatched(t *testing.T) {
	server := newFakeNotificationServer()
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "Twin", Kind: "episode", Sender: "email", Subject: ptr("s"), Body: ptr("b")})
	server.addTemplate(&fakeTemplate{Id: "template-2", Title: "Twin", Kind: "episode", Sender: "slack", Body: ptr("b")})
	server.addTemplate(&fakeTemplate{Id: "template-3", Title: "Twin", Kind: "announcement", Sender: "slack", Body: ptr("b")})
	client := server.client(t)
	cases := map[string]struct {
		raw  map[string]interface{}
		want string
	}{
		"three titles":           {map[string]interface{}{"title": "Twin"}, "3 notification templates matched the title"},
		"two after narrowing":    {map[string]interface{}{"title": "Twin", "sender": "slack"}, "2 notification templates matched the title \"Twin\" (sender slack)"},
		"none after narrowing":   {map[string]interface{}{"title": "Twin", "kind": "adminSummary"}, "0 notification templates matched the title \"Twin\" (kind adminSummary)"},
		"no such title":          {map[string]interface{}{"title": "Nothing"}, "0 notification templates matched the title"},
		"no such id":             {map[string]interface{}{"id": "template-9"}, "0 notification templates matched the id or aka"},
		"neither id nor a title": {map[string]interface{}{}, "set id"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, dataSourceTurbotNotificationTemplate().Schema, c.raw)

			err := dataSourceTurbotNotificationTemplateRead(d, client)

			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestNotificationTemplateDataSourceReadsEveryPage(t *testing.T) {
	server := newFakeNotificationServer()
	server.pageSize = 3
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "Zed", Kind: "episode", Sender: "email", Subject: ptr("s"), Body: ptr("b")})
	d := schema.TestResourceDataRaw(t, dataSourceTurbotNotificationTemplate().Schema, map[string]interface{}{"title": "Zed"})

	if err := dataSourceTurbotNotificationTemplateRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	if d.Id() != "template-1" || server.count("ListNotificationTemplates") < 3 {
		t.Fatalf("found %q in %d pages", d.Id(), server.count("ListNotificationTemplates"))
	}
}

func TestNotificationTemplateDataSourceWithoutPermissionHasNoText(t *testing.T) {
	server := newFakeNotificationServer()
	server.addTemplate(&fakeTemplate{Id: "template-1", Title: "Mine", Kind: "episode", Sender: "email"})
	d := schema.TestResourceDataRaw(t, dataSourceTurbotNotificationTemplate().Schema, map[string]interface{}{"id": "template-1"})

	if err := dataSourceTurbotNotificationTemplateRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	if d.Get("subject") != "" || d.Get("body") != "" {
		t.Fatalf("subject %q body %q", d.Get("subject"), d.Get("body"))
	}
}

// A template already in state, refreshed on a server that has lost its templates or its preview, is
// told so in the provider's words, and stays in state.
func TestNotificationTemplateReadAndImportOnAnUnsupportedServerSaySoAndKeepState(t *testing.T) {
	for name, setup := range map[string]struct {
		configure func(*fakeNotificationServer)
		want      string
	}{
		"no templates in the API": {func(s *fakeNotificationServer) { s.supported = false; s.version = "5.62.0" }, "turbot_notification_template needs Guardrails 5.63 or later. This workspace runs 5.62.0, whose API has no notification templates."},
		"preview off":             {func(s *fakeNotificationServer) { s.previewOn = false }, apiClient.NotificationsPreviewOffMessage},
	} {
		t.Run(name, func(t *testing.T) {
			server := newFakeNotificationServer()
			setup.configure(server)
			client := server.client(t)
			d := schema.TestResourceDataRaw(t, resourceTurbotNotificationTemplate().Schema, testTemplateRaw(nil))
			d.SetId("template-1")

			readErr := resourceTurbotNotificationTemplateRead(d, client)
			_, importErr := resourceTurbotNotificationTemplateImport(d, client)

			for what, err := range map[string]error{"read": readErr, "import": importErr} {
				if err == nil || err.Error() != setup.want {
					t.Fatalf("%s: got %v, want %q", what, err, setup.want)
				}
			}
			if d.Id() != "template-1" {
				t.Fatalf("a refused refresh never drops a template from state, got id %q", d.Id())
			}
		})
	}
}
