package turbot

import (
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/terraform/helper/resource"
	"github.com/hashicorp/terraform/terraform"
	"github.com/turbot/terraform-provider-turbot/apiClient"
)

// What the lifecycle tests of the resources whose life is not the create, update and delete of one object share, and
// the tests of those resources that the table in platform_lifecycle_cases_test.go cannot hold: a mute (the control is
// there already), a mod (it waits for a build), the two attachments (a list on the target) and a shadow resource (it
// writes nothing).

const (
	lifecycleControlID = "300500"
	lifecycleControlTp = "tmod:@turbot/test#/control/types/widgetApproved"
	lifecycleModOrg    = "turbot"
	lifecycleModName   = "test-mod"
)

// controlFixtures puts a control that is not muted on the server.
func controlFixtures(f *fakeGuardrails) {
	f.add(map[string]interface{}{
		"type":   map[string]interface{}{"uri": lifecycleControlTp},
		"state":  "alarm",
		"mute":   nil,
		"turbot": map[string]interface{}{"id": lifecycleControlID, "resourceId": lifecycleParentID},
	})
}

// fastRetries makes a wait for a mod or a shadow resource cost a millisecond, not the half second of the SDK's backoff.
func fastRetries(t *testing.T) {
	t.Helper()
	old := retryPollInterval
	retryPollInterval = time.Millisecond
	t.Cleanup(func() { retryPollInterval = old })
}

// modFixtures puts the registry's versions of the test mod on the server, and makes an install show up in a read only
// after two reads, so each create waits and retries.
func modFixtures(f *fakeGuardrails) {
	platformFixtures(f)
	f.modVersions[lifecycleModOrg+"/"+lifecycleModName] = []string{"5.0.0", "5.0.1", "5.1.0"}
	f.staleReads = 2
}

// fastAttachmentChecks shrinks the confirmation of an attachment write to a few milliseconds.
func fastAttachmentChecks(t *testing.T) {
	t.Helper()
	t.Cleanup(apiClient.SetAttachmentVerification(5, time.Millisecond))
}

// ---- the mute of a control

// A mute can name its control by the resource it is on and its type instead of by id.
func TestControlMuteByResourceAndType(t *testing.T) {
	c := lifecycleCase{resource: "turbot_control_mute", fixtures: controlFixtures}
	f := c.server(t)
	d := c.driver(t, f)
	config := map[string]interface{}{"resource": lifecycleParentAka, "control_type": lifecycleControlTp, "note": "by type"}

	state, err := d.create(config)

	if err != nil {
		t.Fatalf("create: %s", err)
	}
	requireOps(t, f, "muteControl")
	requireInput(t, f, "muteControl", map[string]interface{}{"resource": lifecycleParentAka, "controlType": lifecycleControlTp, "note": "by type"})
	if state.ID != lifecycleControlID || state.Attributes["control_id"] != lifecycleControlID {
		t.Errorf("the mute is of control %s, state holds id %q and control_id %q", lifecycleControlID, state.ID, state.Attributes["control_id"])
	}
	refreshed, err := d.refresh(state)
	if err != nil || refreshed == nil {
		t.Fatalf("read: %v, %v", refreshed, err)
	}
	if diff := d.plan(refreshed, config); !diff.Empty() {
		t.Errorf("planning the configuration that made the mute must show no change, got %v", changedAttributes(diff))
	}
}

// A control unmuted outside Terraform has no mute left: the refresh drops it from state and the next plan mutes it again.
func TestControlMuteUnmutedOutsideTerraform(t *testing.T) {
	c := lifecycleCase{resource: "turbot_control_mute", fixtures: controlFixtures}
	f := c.server(t)
	d := c.driver(t, f)
	config := map[string]interface{}{"control_id": lifecycleControlID, "note": "first"}
	state, err := d.create(config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	f.set(lifecycleControlID, "mute", nil)
	f.forget()

	refreshed, err := d.refresh(state)

	if err != nil || refreshed != nil {
		t.Fatalf("the refresh must drop the mute from state without an error, got %v, %v", refreshed, err)
	}
	if diff := d.plan(nil, config); diff.Empty() {
		t.Errorf("the plan after the control was unmuted must mute it again")
	}
	requireOps(t, f)
}

// ---- the mutes of one run

const (
	lifecycleSecondControlID = "300501"
	lifecycleControlTypeID   = "300900"
	lifecycleSecondControlAk = "tmod:@turbot/test#/control/widgetOther"
)

// twoControlFixtures puts two controls that are not muted on the resource, and the control type of the first as an
// object of its own, so a control type is named by its id as well as its aka.
func twoControlFixtures(f *fakeGuardrails) {
	controlFixtures(f)
	f.add(map[string]interface{}{
		"type":   map[string]interface{}{"uri": lifecycleControlTp + "Other"},
		"state":  "ok",
		"mute":   nil,
		"turbot": map[string]interface{}{"id": lifecycleSecondControlID, "resourceId": lifecycleParentID, "akas": []interface{}{lifecycleSecondControlAk}},
	})
	f.add(map[string]interface{}{
		"type":   map[string]interface{}{"uri": "tmod:@turbot/turbot#/resource/types/controlType"},
		"turbot": map[string]interface{}{"id": lifecycleControlTypeID, "akas": []interface{}{lifecycleControlTp}},
	})
}

func muteCase(fixtures func(f *fakeGuardrails)) lifecycleCase {
	return lifecycleCase{resource: "turbot_control_mute", fixtures: fixtures}
}

// Ten mutes in one run each keep their own note, end date and states, and each sends its own request. Run with -race,
// this is the crash the mutes had when they shared one map: concurrent map writes.
func TestControlMuteTenInOneRun(t *testing.T) {
	const count = 10
	f := muteCase(controlFixtures).server(t)
	var config strings.Builder
	want := map[string]map[string]interface{}{}
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("%d", 400+i)
		f.add(map[string]interface{}{
			"type":   map[string]interface{}{"uri": fmt.Sprintf("%s%d", lifecycleControlTp, i)},
			"state":  "alarm",
			"mute":   nil,
			"turbot": map[string]interface{}{"id": id, "resourceId": lifecycleParentID},
		})
		input := map[string]interface{}{
			"id": id, "note": fmt.Sprintf("note %d", i), "toTimestamp": fmt.Sprintf("%d-01-01T00:00:00.000Z", 2030+i),
			"untilStates": []interface{}{"alarm", fmt.Sprintf("state%d", i)},
		}
		want[id] = input
		fmt.Fprintf(&config, "resource \"turbot_control_mute\" \"m%d\" {\n  control_id = %q\n  note = %q\n  to_timestamp = %q\n  until_states = %s\n}\n",
			i, id, input["note"], input["toTimestamp"], hclArg(input["untilStates"]))
	}

	resource.UnitTest(t, resource.TestCase{
		Providers: f.providers(),
		Steps: []resource.TestStep{{
			Config: config.String(),
			Check: func(*terraform.State) error {
				calls := f.callsTo("muteControl")
				if len(calls) != count {
					return fmt.Errorf("%d mutes were sent, want %d", len(calls), count)
				}
				for _, call := range calls {
					input, _ := call.Variables["input"].(map[string]interface{})
					id := fmt.Sprint(input["id"])
					if !jsonEqual(input, want[id]) {
						return fmt.Errorf("the mute of %s sent\n%s\nwant\n%s", id, prettyJSON(input), prettyJSON(want[id]))
					}
					mute, _ := f.object(id)["mute"].(map[string]interface{})
					if mute["note"] != input["note"] || mute["toTimestamp"] != input["toTimestamp"] || !jsonEqual(mute["untilStates"], input["untilStates"]) {
						return fmt.Errorf("control %s is muted as %v, want %v", id, mute, input)
					}
				}
				return nil
			},
		}},
	})
}

// A mute made after another was updated, and after another was destroyed, sends everything its configuration sets.
func TestControlMuteAfterAnotherIsUpdatedAndDestroyed(t *testing.T) {
	c := muteCase(twoControlFixtures)
	f := c.server(t)
	d := c.driver(t, f)
	first, err := d.create(map[string]interface{}{"control_id": lifecycleControlID, "note": "first"})
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	if first, err = d.p.Apply(d.info, first, d.plan(first, map[string]interface{}{"control_id": lifecycleControlID, "note": "second"})); err != nil {
		t.Fatalf("update: %s", err)
	}
	if _, err = d.destroy(first); err != nil {
		t.Fatalf("destroy: %s", err)
	}
	f.forget()

	_, err = d.create(map[string]interface{}{
		"resource": lifecycleParentAka, "control_type": lifecycleControlTp + "Other", "note": "other",
		"to_timestamp": "2030-01-01T00:00:00.000Z", "until_states": []interface{}{"error"},
	})

	if err != nil {
		t.Fatalf("the second mute: %s", err)
	}
	requireInput(t, f, "muteControl", map[string]interface{}{
		"resource": lifecycleParentAka, "controlType": lifecycleControlTp + "Other", "note": "other",
		"toTimestamp": "2030-01-01T00:00:00.000Z", "untilStates": []interface{}{"error"},
	})
}

// A mute by control and a mute by resource and control type work in one run, in either order, and each sends only
// the way it names its control.
func TestControlMuteByControlAndByTypeInEitherOrder(t *testing.T) {
	byID := map[string]interface{}{"control_id": lifecycleControlID, "note": "by id"}
	byType := map[string]interface{}{"resource": lifecycleParentAka, "control_type": lifecycleControlTp + "Other", "note": "by type"}
	wantByID := map[string]interface{}{"id": lifecycleControlID, "note": "by id"}
	wantByType := map[string]interface{}{"resource": lifecycleParentAka, "controlType": lifecycleControlTp + "Other", "note": "by type"}
	for name, order := range map[string][]map[string]interface{}{"id then type": {byID, byType}, "type then id": {byType, byID}} {
		order := order
		t.Run(name, func(t *testing.T) {
			c := muteCase(twoControlFixtures)
			f := c.server(t)
			d := c.driver(t, f)
			for _, config := range order {
				if _, err := d.create(config); err != nil {
					t.Fatalf("create %v: %s", config, err)
				}
			}
			calls := f.callsTo("muteControl")
			if len(calls) != 2 {
				t.Fatalf("%d mutes were sent, want 2", len(calls))
			}
			for i, config := range order {
				want := wantByID
				if config["resource"] != nil {
					want = wantByType
				}
				if got := calls[i].Variables["input"]; !jsonEqual(got, want) {
					t.Errorf("mute %d sent\n%s\nwant\n%s", i, prettyJSON(got), prettyJSON(want))
				}
			}
			if !muted(f, lifecycleControlID) || !muted(f, lifecycleSecondControlID) {
				t.Errorf("both controls must be muted")
			}
		})
	}
}

func muted(f *fakeGuardrails, id string) bool {
	mute, _ := f.object(id)["mute"].(map[string]interface{})
	return mute != nil
}

// Changing which control is muted unmutes the old one before it mutes the new one.
func TestControlMuteChangingTheControlUnmutesTheOldOne(t *testing.T) {
	c := muteCase(twoControlFixtures)
	f := c.server(t)
	config := func(id string) string {
		return c.hcl(map[string]interface{}{"control_id": id, "note": "moved"})
	}

	resource.UnitTest(t, resource.TestCase{
		Providers: f.providers(),
		Steps: []resource.TestStep{
			{Config: config(lifecycleControlID)},
			{
				Config:    config(lifecycleSecondControlID),
				PreConfig: f.forget,
				Check: func(*terraform.State) error {
					if got := strings.Join(f.ops(), ","); got != "unmuteControl,muteControl" {
						return fmt.Errorf("changing the control sent %s, want the old one unmuted, then the new one muted", got)
					}
					if muted(f, lifecycleControlID) {
						return fmt.Errorf("the old control is still muted")
					}
					if !muted(f, lifecycleSecondControlID) {
						return fmt.Errorf("the new control is not muted")
					}
					return nil
				},
			},
		},
	})
}

// Removing the note, the end date or the states clears it, and the next plan shows no change (the harness fails an
// apply that leaves a plan to make).
func TestControlMuteRemovingSettingsClearsThem(t *testing.T) {
	c := muteCase(controlFixtures)
	f := c.server(t)
	full := map[string]interface{}{
		"control_id": lifecycleControlID, "note": "first", "to_timestamp": "2030-01-01T00:00:00.000Z", "until_states": []interface{}{"alarm"},
	}

	resource.UnitTest(t, resource.TestCase{
		Providers: f.providers(),
		Steps: []resource.TestStep{
			{Config: c.hcl(full)},
			{
				Config:    c.hcl(map[string]interface{}{"control_id": lifecycleControlID}),
				PreConfig: f.forget,
				Check: resource.ComposeTestCheckFunc(
					func(*terraform.State) error {
						// The control is named by its id alone, and the note is sent empty: Guardrails keeps a note left out.
						want := map[string]interface{}{"id": lifecycleControlID, "note": ""}
						if got := f.input("muteControl"); !jsonEqual(got, want) {
							return fmt.Errorf("the update sent\n%s\nwant\n%s", prettyJSON(got), prettyJSON(want))
						}
						mute, _ := f.object(lifecycleControlID)["mute"].(map[string]interface{})
						if mute == nil || mute["toTimestamp"] != nil || mute["untilStates"] != nil || mute["note"] != "" {
							return fmt.Errorf("the control is muted as %v, want no note, end date or states", mute)
						}
						return nil
					},
					resource.TestCheckResourceAttr("turbot_control_mute.test", "note", ""),
					resource.TestCheckResourceAttr("turbot_control_mute.test", "to_timestamp", ""),
					resource.TestCheckResourceAttr("turbot_control_mute.test", "until_states.#", "0"),
				),
			},
		},
	})
}

// A resource or a control type named by aka or by id plans no change and no replacement after an apply, a refresh and
// an import, whichever way the configuration names it.
func TestControlMuteSpellingOfTheTargetPlansNoChange(t *testing.T) {
	resources := map[string]string{"aka": lifecycleParentAka, "id": lifecycleParentID}
	types := map[string]string{"aka": lifecycleControlTp, "id": lifecycleControlTypeID}
	for madeWith, made := range resources {
		for plannedWith, planned := range resources {
			for typeMade, madeType := range types {
				for typePlanned, plannedType := range types {
					name := fmt.Sprintf("resource %s then %s, type %s then %s", madeWith, plannedWith, typeMade, typePlanned)
					made, planned, madeType, plannedType := made, planned, madeType, plannedType
					t.Run(name, func(t *testing.T) {
						c := muteCase(twoControlFixtures)
						f := c.server(t)
						d := c.driver(t, f)
						config := func(resource, controlType string) map[string]interface{} {
							return map[string]interface{}{"resource": resource, "control_type": controlType, "note": "spelled"}
						}
						state, err := d.create(config(made, madeType))
						if err != nil {
							t.Fatalf("create: %s", err)
						}
						refreshed, err := d.refresh(state)
						if err != nil || refreshed == nil {
							t.Fatalf("refresh: %v, %v", refreshed, err)
						}
						imported, err := d.p.ImportState(d.info, state.ID)
						if err != nil || len(imported) != 1 {
							t.Fatalf("import: %v, %v", imported, err)
						}
						afterImport, err := d.refresh(imported[0])
						if err != nil || afterImport == nil {
							t.Fatalf("read after import: %v, %v", afterImport, err)
						}
						f.forget()

						for what, st := range map[string]*terraform.InstanceState{"apply": state, "refresh": refreshed, "import": afterImport} {
							diff := d.plan(st, config(planned, plannedType))
							if !diff.Empty() {
								t.Errorf("planning after the %s shows %v (replaces: %v)", what, changedAttributes(diff), diff.RequiresNew())
							}
						}
						requireOps(t, f)
					})
				}
			}
		}
	}
}

// A control named by its aka is the control named by its id: no change and no replacement after an apply, a refresh
// and an import, and another control is a replacement.
func TestControlMuteControlNamedByAkaPlansNoChange(t *testing.T) {
	c := muteCase(twoControlFixtures)
	f := c.server(t)
	d := c.driver(t, f)
	byAka := map[string]interface{}{"control_id": lifecycleSecondControlAk, "note": "by aka"}
	byID := map[string]interface{}{"control_id": lifecycleSecondControlID, "note": "by aka"}
	state, err := d.create(byAka)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	refreshed, err := d.refresh(state)
	if err != nil || refreshed == nil {
		t.Fatalf("refresh: %v, %v", refreshed, err)
	}
	imported, err := d.p.ImportState(d.info, state.ID)
	if err != nil || len(imported) != 1 {
		t.Fatalf("import: %v, %v", imported, err)
	}
	afterImport, err := d.refresh(imported[0])
	if err != nil || afterImport == nil {
		t.Fatalf("read after import: %v, %v", afterImport, err)
	}
	f.forget()

	for what, st := range map[string]*terraform.InstanceState{"apply": state, "refresh": refreshed, "import": afterImport} {
		for name, config := range map[string]map[string]interface{}{"aka": byAka, "id": byID} {
			if diff := d.plan(st, config); !diff.Empty() {
				t.Errorf("planning the control by its %s after the %s shows %v", name, what, changedAttributes(diff))
			}
		}
	}
	if diff := d.plan(state, with(byAka, lifecycleChange{arg: "control_id", value: lifecycleControlID})); diff == nil || !diff.RequiresNew() {
		t.Errorf("another control must replace the mute, the plan is %v", changedAttributes(diff))
	}
	requireOps(t, f)
}

// A resource that is not the control's resource replaces the mute, and a control type that is not its type does.
func TestControlMuteAnotherTargetReplacesTheMute(t *testing.T) {
	c := muteCase(func(f *fakeGuardrails) { twoControlFixtures(f); platformFixtures(f) })
	f := c.server(t)
	d := c.driver(t, f)
	config := map[string]interface{}{"resource": lifecycleParentAka, "control_type": lifecycleControlTp, "note": "n"}
	state, err := d.create(config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}

	for arg, value := range map[string]string{
		"resource": lifecycleOtherParentAka, "control_type": lifecycleControlTp + "Other",
	} {
		diff := d.plan(state, with(config, lifecycleChange{arg: arg, value: value}))
		if diff == nil || !diff.RequiresNew() {
			t.Errorf("changing %s must replace the mute, the plan is %v", arg, changedAttributes(diff))
		}
	}
}

// An answer with no mute in it is an error, on a create and on an update, not a crash, and the state is not changed
// to a mute Guardrails did not make.
func TestControlMuteAnswerWithNoMute(t *testing.T) {
	c := muteCase(controlFixtures)
	f := c.server(t)
	var noMute atomic.Bool
	f.answerBy(func(call fakeCall) (string, bool) {
		if call.Op == "muteControl" && noMute.Load() {
			return `{"data":{"muteControl":{"mute":null,"state":"alarm","type":{"uri":"x"},"turbot":{"id":"` + lifecycleControlID + `","resourceId":"100"}}}}`, true
		}
		return "", false
	})
	d := c.driver(t, f)
	config := map[string]interface{}{"control_id": lifecycleControlID, "note": "first"}

	noMute.Store(true)
	state, err := d.create(config)
	if err == nil || !strings.Contains(err.Error(), "no mute") {
		t.Fatalf("a create answered with no mute must fail, got %v", err)
	}
	if state != nil && state.ID != "" {
		t.Errorf("the failed create left id %q in state", state.ID)
	}

	noMute.Store(false)
	if state, err = d.create(config); err != nil {
		t.Fatalf("create: %s", err)
	}
	noMute.Store(true)
	if _, err = d.p.Apply(d.info, state, d.plan(state, with(config, sent("note", "second")))); err == nil || !strings.Contains(err.Error(), "no mute") {
		t.Fatalf("an update answered with no mute must fail, got %v", err)
	}
}

// A mute names its control, by id or by resource and control type, and the apply says so before anything is sent.
func TestControlMuteNeedsAControl(t *testing.T) {
	c := muteCase(controlFixtures)
	f := c.server(t)
	d := c.driver(t, f)
	for name, config := range map[string]map[string]interface{}{
		"nothing":          {"note": "x"},
		"a resource alone": {"resource": lifecycleParentAka},
		"a type alone":     {"control_type": lifecycleControlTp},
	} {
		_, err := d.create(config)
		if err == nil || !strings.Contains(err.Error(), "control_id") {
			t.Errorf("%s: the apply must say a mute needs a control, got %v", name, err)
		}
	}
	requireOps(t, f)
}

// ---- a mod

func modConfig(version, timeouts string) string {
	return fmt.Sprintf(`resource "turbot_mod" "test" {
  parent  = %q
  org     = %q
  mod     = %q
  version = %q
%s}
`, lifecycleParentAka, lifecycleModOrg, lifecycleModName, version, timeouts)
}

func modCase() lifecycleCase {
	return lifecycleCase{resource: "turbot_mod", setup: fastRetries, fixtures: modFixtures}
}

// The build of an install shows up only after some reads. The create waits for it, and says so when it takes too long.
func TestModInstallWaitsForTheBuild(t *testing.T) {
	f := modCase().server(t)
	f.staleReads = 3
	d := modCase().driver(t, f)

	state, err := d.create(map[string]interface{}{"parent": lifecycleParentAka, "org": lifecycleModOrg, "mod": lifecycleModName, "version": "5.0.0"})

	if err != nil {
		t.Fatalf("create: %s", err)
	}
	if state.ID == "" || state.Attributes["version_current"] != "5.0.0" {
		t.Errorf("the mod is not in state: %v", state)
	}
	builds := 0
	for _, call := range f.recorded() {
		if strings.Contains(call.Query, `"build"`) {
			builds++
		}
	}
	if builds != 4 {
		t.Errorf("the create read the build %d times, want 4: three that still showed the old one and the one that matched", builds)
	}
}

func TestModInstallThatNeverFinishesFailsAndLeavesTheModInstalled(t *testing.T) {
	c := modCase()
	f := c.server(t)
	f.staleReads = 1 << 30
	steps := []resource.TestStep{{
		Config:      modConfig("5.0.0", "  timeouts {\n    create = \"100ms\"\n  }\n"),
		ExpectError: regexp.MustCompile("Turbot mod installation timed out"),
	}}

	resource.UnitTest(t, resource.TestCase{Providers: f.providers(), Steps: steps})

	requireOps(t, f, "installMod")
	if !f.has("tmod:@turbot/test-mod") {
		t.Fatalf("the install was accepted, so the mod is on the server")
	}
	// Nothing is in state, so the next apply cannot know it is its own install: it says so, and names how to adopt it.
	d := c.driver(t, f)
	_, err := d.create(map[string]interface{}{"parent": lifecycleParentAka, "org": lifecycleModOrg, "mod": lifecycleModName, "version": "5.0.0"})
	if err == nil || !strings.Contains(err.Error(), "already installed") {
		t.Errorf("a second create must refuse a mod that is installed, got %v", err)
	}
}

func TestModInstallStopsOnAnErrorWhileItWaits(t *testing.T) {
	c := modCase()
	f := c.server(t)
	f.answerBy(func(call fakeCall) (string, bool) {
		if strings.Contains(call.Query, `"build"`) {
			return graphqlError("Forbidden: Insufficient permissions for the mod"), true
		}
		return "", false
	})
	d := c.driver(t, f)

	state, err := d.create(map[string]interface{}{"parent": lifecycleParentAka, "org": lifecycleModOrg, "mod": lifecycleModName, "version": "5.0.0"})

	if err == nil || !strings.Contains(err.Error(), "Insufficient permissions for the mod") {
		t.Fatalf("the error of the read must reach the person, got %v", err)
	}
	if state != nil && state.ID != "" {
		t.Errorf("a create that failed left id %q in state", state.ID)
	}
	if got := len(f.callsTo("installMod")); got != 1 {
		t.Errorf("sent installMod %d times, want once: an error is not retried", got)
	}
}

// A version range installs the highest version it allows. A version change that picks the version already installed
// writes nothing, and a newer version in the registry is installed when the next refresh has seen it.
func TestModVersionRangeInstallsOnlyWhenTheVersionChanges(t *testing.T) {
	c := modCase()
	f := c.server(t)
	d := c.driver(t, f)
	args := map[string]interface{}{"parent": lifecycleParentAka, "org": lifecycleModOrg, "mod": lifecycleModName, "version": "^5.0.0"}
	state, err := d.create(args)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	if state.Attributes["version_current"] != "5.1.0" {
		t.Fatalf("^5.0.0 installs %q, want the highest, 5.1.0", state.Attributes["version_current"])
	}
	requireInput(t, f, "installMod", map[string]interface{}{"parent": lifecycleParentAka, "org": lifecycleModOrg, "mod": lifecycleModName, "version": "^5.0.0"})

	t.Run("a new range that picks the installed version writes nothing", func(t *testing.T) {
		f.forget()
		changed := with(args, lifecycleChange{arg: "version", value: "~5.1.0"})
		diff := d.plan(state, changed)
		if diff.Empty() {
			t.Fatalf("the version changed, so the plan must show it")
		}
		after, err := d.p.Apply(d.info, state, diff)
		if err != nil {
			t.Fatalf("update: %s", err)
		}
		requireOps(t, f)
		if after.Attributes["version"] != "~5.1.0" || after.Attributes["version_current"] != "5.1.0" {
			t.Errorf("state holds version %q and version_current %q", after.Attributes["version"], after.Attributes["version_current"])
		}
	})

	t.Run("a newer version is installed once a refresh has seen it", func(t *testing.T) {
		f.forget()
		f.mu.Lock()
		f.modVersions[lifecycleModOrg+"/"+lifecycleModName] = append(f.modVersions[lifecycleModOrg+"/"+lifecycleModName], "5.2.0")
		f.mu.Unlock()
		refreshed, err := d.refresh(state)
		if err != nil {
			t.Fatalf("refresh: %s", err)
		}
		diff := d.plan(refreshed, args)
		if diff.Empty() {
			t.Fatalf("5.2.0 is available and satisfies ^5.0.0, so the plan must update the mod")
		}
		after, err := d.p.Apply(d.info, refreshed, diff)
		if err != nil {
			t.Fatalf("update: %s", err)
		}
		requireOps(t, f, "installMod")
		if after.Attributes["version_current"] != "5.2.0" {
			t.Errorf("version_current is %q, want 5.2.0", after.Attributes["version_current"])
		}
	})
}

// ---- the two attachments

const (
	attachPackID       = "600"
	attachPackAka      = "tmod:@turbot/test#/pack/one"
	attachOtherPackAka = "tmod:@turbot/test#/pack/two"
)

type attachmentCase struct {
	resource string
	pack     string // the argument that names the pack
}

var attachmentCases = []attachmentCase{
	{resource: "turbot_policy_pack_attachment", pack: "policy_pack"},
	{resource: "turbot_smart_folder_attachment", pack: "smart_folder"},
}

func attachmentFixtures(f *fakeGuardrails) {
	for id, aka := range map[string]string{attachPackID: attachPackAka, "601": attachOtherPackAka} {
		f.add(map[string]interface{}{
			"type":   map[string]interface{}{"uri": "tmod:@turbot/turbot#/resource/types/smartFolder"},
			"turbot": map[string]interface{}{"id": id, "akas": []interface{}{aka}},
		})
	}
}

func (a attachmentCase) config() map[string]interface{} {
	return map[string]interface{}{"resource": lifecycleParentAka, a.pack: attachPackAka}
}

func (a attachmentCase) lifecycle() lifecycleCase {
	return lifecycleCase{resource: a.resource, fixtures: attachmentFixtures, setup: fastAttachmentChecks, config: a.config()}
}

// attachedTo is the ids of the packs attached to the parent, as the server keeps them.
func attachedTo(f *fakeGuardrails) []interface{} {
	return fakeList(f.object(lifecycleParentID)["attachedSmartFolders"])
}

func attachedReads(f *fakeGuardrails) int {
	reads := 0
	for _, call := range f.recorded() {
		if !call.Mutation && strings.Contains(call.Query, "attachedSmartFolders") {
			reads++
		}
	}
	return reads
}

func forEachAttachment(t *testing.T, run func(t *testing.T, a attachmentCase)) {
	for _, a := range attachmentCases {
		a := a
		t.Run(a.resource, func(t *testing.T) { run(t, a) })
	}
}

// Create attaches the pack by its id, a read finds it, an import brings it back, and delete detaches it.
func TestAttachmentLifecycle(t *testing.T) {
	forEachAttachment(t, func(t *testing.T, a attachmentCase) {
		c := a.lifecycle()
		f := c.server(t)
		wantID := attachPackID + "_" + lifecycleParentAka
		resource.UnitTest(t, resource.TestCase{
			Providers: f.providers(),
			Steps: []resource.TestStep{{
				Config: c.hcl(c.config),
				Check: func(s *terraform.State) error {
					requireOps(t, f, "attachSmartFolders")
					requireInput(t, f, "attachSmartFolders", map[string]interface{}{"resource": lifecycleParentAka, "smartFolders": attachPackID})
					if got := attachedTo(f); len(got) != 1 || got[0] != attachPackID {
						return fmt.Errorf("the pack is not attached: %v", got)
					}
					rs := s.RootModule().Resources[c.address()]
					if rs == nil || rs.Primary.ID != wantID || rs.Primary.Attributes[a.pack] != attachPackID {
						return fmt.Errorf("state holds %v, want id %s and %s %s", rs, wantID, a.pack, attachPackID)
					}
					return nil
				},
			}, {
				// A read and a plan of the same configuration, with the pack named by its aka, show no change.
				Config:   c.hcl(c.config),
				PlanOnly: true,
			}, {
				ResourceName: c.address(), ImportState: true, ImportStateVerify: true,
			}},
			CheckDestroy: func(*terraform.State) error {
				requireInput(t, f, "detachSmartFolders", map[string]interface{}{"resource": lifecycleParentAka, "smartFolders": attachPackID})
				if got := attachedTo(f); len(got) != 0 {
					return fmt.Errorf("the destroy left %v attached", got)
				}
				return nil
			},
		})
	})
}

// An attachment has no update: changing either argument replaces it. And after an import, planning shows no change.
func TestAttachmentChangeReplaces(t *testing.T) {
	forEachAttachment(t, func(t *testing.T, a attachmentCase) {
		c := a.lifecycle()
		f := c.server(t)
		d := c.driver(t, f)
		state, err := d.create(c.config)
		if err != nil {
			t.Fatalf("create: %s", err)
		}
		for arg, value := range map[string]string{a.pack: attachOtherPackAka, "resource": lifecycleOtherParentAka} {
			if diff := d.plan(state, with(c.config, lifecycleChange{arg: arg, value: value})); !diff.RequiresNew() {
				t.Errorf("changing %s must plan a replacement, the plan is %v", arg, changedAttributes(diff))
			}
		}
		if diff := d.plan(state, c.config); !diff.Empty() {
			t.Errorf("planning the configuration that made the attachment must show no change, got %v", changedAttributes(diff))
		}
		imported, err := d.p.ImportState(d.info, state.ID)
		if err != nil || len(imported) != 1 {
			t.Fatalf("import: %v, %v", imported, err)
		}
		afterImport, err := d.refresh(imported[0])
		if err != nil || afterImport == nil {
			t.Fatalf("read after import: %v, %v", afterImport, err)
		}
		if diff := d.plan(afterImport, c.config); !diff.Empty() {
			t.Errorf("planning after an import and a read must show no change, got %v", changedAttributes(diff))
		}
	})
}

// A pack detached outside Terraform, or a target that is gone, is planned for creation again. Any other failure to read
// the list fails the refresh and keeps the attachment in state.
func TestAttachmentDeletedOutsideTerraform(t *testing.T) {
	forEachAttachment(t, func(t *testing.T, a attachmentCase) {
		for name, undo := range map[string]func(f *fakeGuardrails){
			"detached":       func(f *fakeGuardrails) { f.set(lifecycleParentID, "attachedSmartFolders", []interface{}{}) },
			"target removed": func(f *fakeGuardrails) { f.remove(lifecycleParentID) },
		} {
			undo := undo
			t.Run(name, func(t *testing.T) {
				c := a.lifecycle()
				f := c.server(t)
				d := c.driver(t, f)
				state, err := d.create(c.config)
				if err != nil {
					t.Fatalf("create: %s", err)
				}
				undo(f)
				f.forget()

				refreshed, err := d.refresh(state)

				if err != nil || refreshed != nil {
					t.Fatalf("the refresh must drop the attachment from state without an error, got %v, %v", refreshed, err)
				}
				if diff := d.plan(nil, c.config); diff.Empty() {
					t.Errorf("the plan must attach the pack again")
				}
				requireOps(t, f)
			})
		}

		t.Run("a read that fails keeps it", func(t *testing.T) {
			c := a.lifecycle()
			f := c.server(t)
			d := c.driver(t, f)
			state, err := d.create(c.config)
			if err != nil {
				t.Fatalf("create: %s", err)
			}
			f.failOn("resource", "Forbidden: Insufficient permissions for resource 100")

			refreshed, err := d.refresh(state)

			if err == nil || !strings.Contains(err.Error(), "Insufficient permissions") {
				t.Errorf("the error must reach the person, got %v", err)
			}
			if refreshed == nil || refreshed.ID != state.ID {
				t.Errorf("a failed read must keep the attachment in state, got %v", refreshed)
			}
		})
	})
}

// An error from the server on attach or detach reaches the person, and a failed detach leaves the attachment in state.
func TestAttachmentServerErrors(t *testing.T) {
	const denied = "Forbidden: Insufficient permissions for resource 100"
	forEachAttachment(t, func(t *testing.T, a attachmentCase) {
		t.Run("attach", func(t *testing.T) {
			c := a.lifecycle()
			f := c.server(t)
			d := c.driver(t, f)
			f.failOn("attachSmartFolders", denied)

			state, err := d.create(c.config)

			if err == nil || !strings.Contains(err.Error(), denied) {
				t.Fatalf("the server's error must reach the person, got %v", err)
			}
			if state != nil && state.ID != "" {
				t.Errorf("a failed attach left id %q in state", state.ID)
			}
		})
		t.Run("a pack that is not there", func(t *testing.T) {
			c := a.lifecycle()
			f := c.server(t)
			d := c.driver(t, f)

			_, err := d.create(map[string]interface{}{"resource": lifecycleParentAka, a.pack: "tmod:@turbot/test#/pack/missing"})

			if err == nil || !strings.Contains(err.Error(), "not found") {
				t.Errorf("a pack that does not exist must say so, got %v", err)
			}
			requireOps(t, f)
		})
		t.Run("detach", func(t *testing.T) {
			c := a.lifecycle()
			f := c.server(t)
			d := c.driver(t, f)
			state, err := d.create(c.config)
			if err != nil {
				t.Fatalf("create: %s", err)
			}
			f.failOn("detachSmartFolders", denied)

			after, err := d.destroy(state)

			if err == nil || !strings.Contains(err.Error(), denied) {
				t.Fatalf("the server's error must reach the person, got %v", err)
			}
			if after == nil || after.ID != state.ID {
				t.Errorf("a failed detach must leave the attachment in state, got %v", after)
			}
			f.healOp("detachSmartFolders")
			if after, err = d.destroy(after); err != nil || (after != nil && after.ID != "") {
				t.Errorf("the detach after the server recovered: %v, %v", after, err)
			}
			if got := attachedTo(f); len(got) != 0 {
				t.Errorf("the pack is still attached: %v", got)
			}
		})
	})
}

// The list of attachments is not at once consistent, so a write is confirmed by reading it back, and tried again.
func TestAttachmentWritesAreConfirmedAfterARetry(t *testing.T) {
	forEachAttachment(t, func(t *testing.T, a attachmentCase) {
		t.Run("an attach that shows up after two reads", func(t *testing.T) {
			c := a.lifecycle()
			f := c.server(t)
			f.attachmentLag = 2
			d := c.driver(t, f)

			state, err := d.create(c.config)

			if err != nil || state == nil || state.ID == "" {
				t.Fatalf("create: %v, %v", state, err)
			}
			if got := attachedReads(f); got != 3 {
				t.Errorf("the attach was confirmed after %d reads of the list, want 3: two that did not show it, one that did", got)
			}
		})
		t.Run("an attach that never shows up", func(t *testing.T) {
			c := a.lifecycle()
			f := c.server(t)
			f.attachmentsLost = 1
			d := c.driver(t, f)

			state, err := d.create(c.config)

			if err == nil || !strings.Contains(err.Error(), "is not attached") {
				t.Fatalf("an attach the list never shows must fail, got %v", err)
			}
			if state != nil && state.ID != "" {
				t.Errorf("a failed attach left id %q in state", state.ID)
			}
			if got := attachedReads(f); got != 5 {
				t.Errorf("the attach was read back %d times, want the 5 of the budget", got)
			}
		})
		t.Run("a detach that shows up after two reads", func(t *testing.T) {
			c := a.lifecycle()
			f := c.server(t)
			d := c.driver(t, f)
			state, err := d.create(c.config)
			if err != nil {
				t.Fatalf("create: %s", err)
			}
			f.forget()
			f.attachmentLag = 2

			after, err := d.destroy(state)

			if err != nil || (after != nil && after.ID != "") {
				t.Fatalf("destroy: %v, %v", after, err)
			}
			if got := attachedReads(f); got != 3 {
				t.Errorf("the detach was confirmed after %d reads of the list, want 3", got)
			}
		})
		t.Run("a detach that never shows up", func(t *testing.T) {
			c := a.lifecycle()
			f := c.server(t)
			d := c.driver(t, f)
			state, err := d.create(c.config)
			if err != nil {
				t.Fatalf("create: %s", err)
			}
			f.detachesLost = 1

			after, err := d.destroy(state)

			if err == nil || !strings.Contains(err.Error(), "still attached") {
				t.Fatalf("a detach the list never shows must fail, got %v", err)
			}
			if after == nil || after.ID != state.ID {
				t.Errorf("a detach that was lost must leave the attachment in state, got %v", after)
			}
		})
	})
}

// ---- a shadow resource

const shadowAka = "arn:test:thing"

func shadowFixtures(f *fakeGuardrails) {
	f.add(map[string]interface{}{
		"type":   map[string]interface{}{"uri": "tmod:@turbot/test#/resource/types/thing"},
		"title":  "thing",
		"turbot": map[string]interface{}{"id": "700", "parentId": lifecycleParentID, "akas": []interface{}{shadowAka}},
	})
}

func shadowCase() lifecycleCase {
	return lifecycleCase{resource: "turbot_shadow_resource", fixtures: shadowFixtures, setup: fastRetries}
}

// appearAfter puts an object on the server when the n-th read of a resource arrives, as a stack that finishes would.
func appearAfter(f *fakeGuardrails, n int, obj map[string]interface{}) {
	reads := 0
	f.answerBy(func(call fakeCall) (string, bool) {
		if call.Op == "resource" || call.Op == "resourceList" {
			reads++
			if reads == n {
				f.add(obj)
			}
		}
		return "", false
	})
}

func thing(id, aka string) map[string]interface{} {
	return map[string]interface{}{
		"type": map[string]interface{}{"uri": "tmod:@turbot/test#/resource/types/thing"}, "title": "late",
		"turbot": map[string]interface{}{"id": id, "parentId": lifecycleParentID, "akas": []interface{}{aka}},
	}
}

// A shadow resource writes nothing: it waits for a resource to appear, and delete only takes it out of state.
func TestShadowResourceLifecycle(t *testing.T) {
	for name, config := range map[string]map[string]interface{}{
		"by resource": {"resource": shadowAka},
		"by filter":   {"filter": "aka:" + shadowAka},
	} {
		config := config
		t.Run(name, func(t *testing.T) {
			c := shadowCase()
			c.config = config
			f := c.server(t)
			resource.UnitTest(t, resource.TestCase{
				Providers: f.providers(),
				Steps: []resource.TestStep{{
					Config: c.hcl(config),
					Check: func(s *terraform.State) error {
						if rs := s.RootModule().Resources[c.address()]; rs == nil || rs.Primary.ID != "700" {
							return fmt.Errorf("state holds %v, want id 700", rs)
						}
						return nil
					},
				}, {
					Config: c.hcl(config), PlanOnly: true,
				}},
				CheckDestroy: func(*terraform.State) error {
					if !f.has("700") {
						return fmt.Errorf("the destroy removed the resource it only watched")
					}
					return nil
				},
			})
			requireOps(t, f)
		})
	}
}

// After an import the state holds the id and neither argument, so planning wants a replacement: an import cannot bring
// back what the shadow resource watches for, and the test names both.
func TestShadowResourceImport(t *testing.T) {
	c := shadowCase()
	c.config = map[string]interface{}{"resource": shadowAka}
	f := c.server(t)
	d := c.driver(t, f)

	imported, err := d.p.ImportState(d.info, "700")
	if err != nil || len(imported) != 1 {
		t.Fatalf("import: %v, %v", imported, err)
	}
	state, err := d.refresh(imported[0])

	if err != nil || state == nil || state.ID != "700" {
		t.Fatalf("read after import: %v, %v", state, err)
	}
	for _, arg := range []string{"resource", "filter"} {
		if got := state.Attributes[arg]; got != "" {
			t.Errorf("an import cannot bring back %s, but the state holds %q", arg, got)
		}
	}
	if diff := d.plan(state, c.config); !diff.RequiresNew() {
		t.Errorf("planning after an import offers the resource to watch for again, as a replacement: %v", changedAttributes(diff))
	}
	requireOps(t, f)
}

// A shadow resource has no update: changing what it watches replaces it.
func TestShadowResourceChangeReplaces(t *testing.T) {
	c := shadowCase()
	c.config = map[string]interface{}{"resource": shadowAka}
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(c.config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}

	for _, changed := range []map[string]interface{}{{"resource": "arn:test:other"}, {"filter": "aka:arn:test:other"}} {
		if diff := d.plan(state, changed); !diff.RequiresNew() {
			t.Errorf("changing to %v must plan a replacement, the plan is %v", changed, changedAttributes(diff))
		}
	}
	if diff := d.plan(state, c.config); !diff.Empty() {
		t.Errorf("planning the configuration that made it must show no change, got %v", changedAttributes(diff))
	}
}

// A resource deleted outside Terraform takes the shadow resource out of state, and the plan creates it again.
func TestShadowResourceDeletedOutsideTerraform(t *testing.T) {
	c := shadowCase()
	c.config = map[string]interface{}{"resource": shadowAka}
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(c.config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	f.remove("700")

	refreshed, err := d.refresh(state)

	if err != nil || refreshed != nil {
		t.Fatalf("the refresh must drop it from state without an error, got %v, %v", refreshed, err)
	}
	if diff := d.plan(nil, c.config); diff.Empty() {
		t.Errorf("the plan must create it again")
	}
	requireOps(t, f)
}

func TestShadowResourceWaitsAndRetries(t *testing.T) {
	t.Run("a resource that appears after three reads", func(t *testing.T) {
		c := shadowCase()
		f := c.server(t)
		appearAfter(f, 4, thing("701", "arn:test:late"))
		d := c.driver(t, f)

		state, err := d.create(map[string]interface{}{"resource": "arn:test:late"})

		if err != nil || state == nil || state.ID != "701" {
			t.Fatalf("create: %v, %v", state, err)
		}
		if got := len(f.callsTo("resource")); got < 4 {
			t.Errorf("the create read the resource %d times, want it to have waited for the fourth", got)
		}
	})
	// A filter that matches nothing yet is waited on, as a resource named by aka is: the shadow is often made before
	// Guardrails has discovered what it watches.
	t.Run("a filter that matches nothing yet", func(t *testing.T) {
		c := shadowCase()
		f := c.server(t)
		appearAfter(f, 3, thing("701", "arn:test:late"))
		d := c.driver(t, f)

		state, err := d.create(map[string]interface{}{"filter": "aka:arn:test:late"})

		if err != nil || state == nil || state.ID != "701" {
			t.Fatalf("create: %v, %v", state, err)
		}
		if got := len(f.callsTo("resourceList")); got < 3 {
			t.Errorf("the create listed resources %d times, want it to have waited for the third", got)
		}
	})
	t.Run("a filter that never matches", func(t *testing.T) {
		c := shadowCase()
		f := c.server(t)
		steps := []resource.TestStep{{
			Config:      "resource \"turbot_shadow_resource\" \"test\" {\n  filter = \"aka:arn:test:never\"\n  timeouts {\n    create = \"100ms\"\n  }\n}\n",
			ExpectError: regexp.MustCompile(`turbot shadow resource creation failed: nothing matched filter "aka:arn:test:never"`),
		}}

		resource.UnitTest(t, resource.TestCase{Providers: f.providers(), Steps: steps})

		if got := len(f.callsTo("resourceList")); got < 2 {
			t.Errorf("a filter that matches nothing was tried %d times, want it retried until the timeout", got)
		}
		requireOps(t, f)
	})
	t.Run("a resource that never appears", func(t *testing.T) {
		c := shadowCase()
		f := c.server(t)
		steps := []resource.TestStep{{
			Config:      "resource \"turbot_shadow_resource\" \"test\" {\n  resource = \"arn:test:never\"\n  timeouts {\n    create = \"100ms\"\n  }\n}\n",
			ExpectError: regexp.MustCompile("turbot shadow resource creation failed: .*not found"),
		}}

		resource.UnitTest(t, resource.TestCase{Providers: f.providers(), Steps: steps})

		requireOps(t, f)
	})
	t.Run("a server that keeps failing", func(t *testing.T) {
		c := shadowCase()
		f := c.server(t)
		f.failOn("resource", "Forbidden: Insufficient permissions for resource arn:test:thing")
		d := c.driver(t, f)

		state, err := d.create(map[string]interface{}{"resource": shadowAka})

		if err == nil || !strings.Contains(err.Error(), "Insufficient permissions") {
			t.Fatalf("the server's error must reach the person, got %v", err)
		}
		if state != nil && state.ID != "" {
			t.Errorf("a failed create left id %q in state", state.ID)
		}
		if got := len(f.callsTo("resource")); got != 5 {
			t.Errorf("an error that is not a not-found is tried %d times, want 5", got)
		}
	})
	t.Run("a filter that matches two", func(t *testing.T) {
		c := shadowCase()
		f := c.server(t)
		f.add(map[string]interface{}{
			"title":  "thing",
			"turbot": map[string]interface{}{"id": "702", "akas": []interface{}{"arn:test:twin"}},
		})
		f.add(map[string]interface{}{
			"title":  "thing",
			"turbot": map[string]interface{}{"id": "703", "akas": []interface{}{"arn:test:twin"}},
		})
		d := c.driver(t, f)

		_, err := d.create(map[string]interface{}{"filter": "aka:arn:test:twin"})

		if err == nil || !strings.Contains(err.Error(), "returned 2 items") {
			t.Errorf("a filter with two matches must say so, got %v", err)
		}
	})
	t.Run("neither argument, and both", func(t *testing.T) {
		c := shadowCase()
		f := c.server(t)
		d := c.driver(t, f)

		// With neither argument there is nothing to plan, so the create is handed an empty diff.
		if _, err := d.p.Apply(d.info, nil, &terraform.InstanceDiff{Attributes: map[string]*terraform.ResourceAttrDiff{}}); err == nil ||
			!strings.Contains(err.Error(), "one of resource or filter should be specified") {
			t.Errorf("a shadow resource with neither argument must say so, got %v", err)
		}
		if _, err := d.create(map[string]interface{}{"resource": shadowAka, "filter": "aka:" + shadowAka}); err == nil ||
			!strings.Contains(err.Error(), "must not both be specified") {
			t.Errorf("a shadow resource with both arguments must say so, got %v", err)
		}
		requireOps(t, f)
	})
}

// ---- turbot_resource: the whole data and metadata

// full_data and full_metadata hold everything Guardrails keeps, so a change made outside Terraform shows in the plan,
// where data and metadata hold only the keys the configuration names.
func TestResourceFullDataAndMetadata(t *testing.T) {
	c := lifecycleCase{resource: "turbot_resource"}
	config := map[string]interface{}{
		"parent": lifecycleParentAka, "type": lifecycleWidgetType, "full_data": `{"name":"w1","size":1}`, "full_metadata": `{"owner":"a"}`,
	}
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	requireInput(t, f, "createResource", map[string]interface{}{
		"parent": lifecycleParentAka, "type": lifecycleWidgetType,
		"data": map[string]interface{}{"name": "w1", "size": 1}, "metadata": map[string]interface{}{"owner": "a"},
	})
	refreshed, err := d.refresh(state)
	if err != nil || refreshed == nil {
		t.Fatalf("read: %v, %v", refreshed, err)
	}
	if diff := d.plan(refreshed, config); !diff.Empty() {
		t.Fatalf("planning the configuration that made the resource must show no change, got %v", changedAttributes(diff))
	}

	f.set(state.ID, "extra", "added in the console")
	refreshed, err = d.refresh(refreshed)
	if err != nil {
		t.Fatalf("read: %s", err)
	}
	if diff := d.plan(refreshed, config); diff.Empty() {
		t.Errorf("a key added outside Terraform must show in the plan of full_data")
	}

	// An update sends every key the new value drops, and every key added outside Terraform, as null: that is how
	// Guardrails removes it.
	changed := with(config, lifecycleChange{arg: "full_data", value: `{"name":"w2"}`}, lifecycleChange{arg: "full_metadata", value: `{"owner":"b"}`})
	f.forget()
	updated, err := d.p.Apply(d.info, refreshed, d.plan(refreshed, changed))
	if err != nil {
		t.Fatalf("update: %s", err)
	}
	requireOps(t, f, "updateResource")
	requireInput(t, f, "updateResource", map[string]interface{}{
		"id": state.ID, "parent": lifecycleParentID,
		"data":     map[string]interface{}{"name": "w2", "size": nil, "extra": nil},
		"metadata": map[string]interface{}{"owner": "b"},
	})
	if updated, err = d.refresh(updated); err != nil || updated == nil {
		t.Fatalf("read: %v, %v", updated, err)
	}
	if diff := d.plan(updated, changed); !diff.Empty() {
		t.Errorf("planning the configuration that updated the resource must show no change, got %v", changedAttributes(diff))
	}
	// The same drift is not seen by data, which holds only the keys the configuration names.
	dataConfig := map[string]interface{}{"parent": lifecycleParentAka, "type": lifecycleWidgetType, "data": `{"name":"w1","size":1}`}
	dataState, err := d.create(dataConfig)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	f.set(dataState.ID, "extra", "added in the console")
	dataState, err = d.refresh(dataState)
	if err != nil {
		t.Fatalf("read: %s", err)
	}
	if diff := d.plan(dataState, dataConfig); !diff.Empty() {
		t.Errorf("a key the configuration does not name must not show in the plan of data, got %v", changedAttributes(diff))
	}
}

// ---- a policy setting that holds a template

// A setting holds a value or a template with the input it reads, and the table's case holds the value. The template, its
// input, and a change to either are sent, read back and imported.
func TestPolicySettingTemplateLifecycle(t *testing.T) {
	c := lifecycleCase{resource: "turbot_policy_setting"}
	config := map[string]interface{}{
		"type": lifecycleSettingType, "resource": lifecycleParentAka, "template": "{{ $.name }}", "template_input": "- \"{ item { Id } }\"\n- \"{ other { Id } }\"\n",
	}
	f := c.server(t)
	d := c.driver(t, f)

	state, err := d.create(config)

	if err != nil {
		t.Fatalf("create: %s", err)
	}
	requireOps(t, f, "createPolicySetting")
	requireInput(t, f, "createPolicySetting", map[string]interface{}{
		"type": lifecycleSettingType, "resource": lifecycleParentAka, "precedence": "REQUIRED",
		"template": "{{ $.name }}", "templateInput": []interface{}{"{ item { Id } }", "{ other { Id } }"},
	})
	refreshed, err := d.refresh(state)
	if err != nil || refreshed == nil {
		t.Fatalf("read: %v, %v", refreshed, err)
	}
	if diff := d.plan(refreshed, config); !diff.Empty() {
		t.Errorf("planning the configuration that made the setting must show no change, got %v", changedAttributes(diff))
	}

	f.forget()
	changed := with(config, lifecycleChange{arg: "template", value: "{{ $.other }}"}, lifecycleChange{arg: "template_input", value: "- \"{ second { Id } }\"\n"})
	after, err := d.p.Apply(d.info, refreshed, d.plan(refreshed, changed))
	if err != nil {
		t.Fatalf("update: %s", err)
	}
	requireOps(t, f, "updatePolicySetting")
	requireInput(t, f, "updatePolicySetting", map[string]interface{}{
		"id": state.ID, "precedence": "REQUIRED", "template": "{{ $.other }}", "templateInput": []interface{}{"{ second { Id } }"},
	})

	imported, err := d.p.ImportState(d.info, after.ID)
	if err != nil || len(imported) != 1 {
		t.Fatalf("import: %v, %v", imported, err)
	}
	afterImport, err := d.refresh(imported[0])
	if err != nil || afterImport == nil {
		t.Fatalf("read after import: %v, %v", afterImport, err)
	}
	if diff := d.plan(afterImport, changed); !diff.Empty() {
		t.Errorf("planning after an import and a read must show no change, got %v", changedAttributes(diff))
	}
}
