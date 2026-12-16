package turbot

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform/terraform"
)

// An update reads the old value of an argument from the state, and the state holds none when the resource was
// imported, when the argument is new, or when the configuration switches from data to full_data. An empty string is
// not JSON, so these updates used to fail with "unexpected end of JSON input" before anything was sent. A file's
// content is optional too, and a file without it could never be put again. These tests run each case against the fake
// Guardrails server (fake_guardrails_test.go): no workspace.

// platformCase is the lifecycle case of one resource.
func platformCase(t *testing.T, resource string) lifecycleCase {
	t.Helper()
	for _, c := range platformLifecycleCases() {
		if c.resource == resource {
			return c
		}
	}
	t.Fatalf("no lifecycle case for %s", resource)
	return lifecycleCase{}
}

// apply plans the configuration against the state and applies the plan.
func (d *lifecycleDriver) apply(state *terraform.InstanceState, args map[string]interface{}) (*terraform.InstanceState, error) {
	d.t.Helper()
	return d.p.Apply(d.info, state, d.plan(state, args))
}

// settled reads the object again and requires that planning the same configuration finds nothing to change.
func (d *lifecycleDriver) settled(state *terraform.InstanceState, args map[string]interface{}) *terraform.InstanceState {
	d.t.Helper()
	refreshed, err := d.refresh(state)
	if err != nil || refreshed == nil {
		d.t.Fatalf("read: %v, %v", refreshed, err)
	}
	if diff := d.plan(refreshed, args); !diff.Empty() {
		d.t.Fatalf("planning the configuration that was just applied must show no change, got %v", changedAttributes(diff))
	}
	return refreshed
}

func widgetConfig(extra map[string]interface{}) map[string]interface{} {
	config := map[string]interface{}{"parent": lifecycleParentAka, "type": lifecycleWidgetType}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

func TestResourceUpdateAfterImport(t *testing.T) {
	c := platformCase(t, "turbot_resource")
	f := c.server(t)
	d := c.driver(t, f)
	made, err := d.create(widgetConfig(map[string]interface{}{"data": `{"name":"old"}`}))
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	imported, err := d.p.ImportState(d.info, made.ID)
	if err != nil || len(imported) != 1 {
		t.Fatalf("import: %v, %v", imported, err)
	}
	state, err := d.refresh(imported[0])
	if err != nil || state == nil {
		t.Fatalf("read after import: %v, %v", state, err)
	}

	config := widgetConfig(map[string]interface{}{"data": `{"name":"w1","size":1}`, "metadata": `{"owner":"a"}`})
	f.forget()
	updated, err := d.apply(state, config)
	if err != nil {
		t.Fatalf("an imported resource must be updated: %s", err)
	}
	requireOps(t, f, "updateResource")
	requireInput(t, f, "updateResource", map[string]interface{}{
		"id": made.ID, "parent": lifecycleParentID,
		"data": map[string]interface{}{"name": "w1", "size": 1}, "metadata": map[string]interface{}{"owner": "a"},
	})
	d.settled(updated, config)
}

// Metadata, in its plain or its full form, is added to a resource made without it, changed, and removed again, as keys or as the whole argument.
func TestResourceMetadataAddedChangedRemoved(t *testing.T) {
	for _, arg := range []string{"metadata", "full_metadata"} {
		arg := arg
		t.Run(arg, func(t *testing.T) {
			c := platformCase(t, "turbot_resource")
			f := c.server(t)
			d := c.driver(t, f)
			base := map[string]interface{}{"data": `{"name":"w1"}`}
			state, err := d.create(widgetConfig(base))
			if err != nil {
				t.Fatalf("create: %s", err)
			}
			state = d.settled(state, widgetConfig(base))

			steps := []struct {
				value string
				want  map[string]interface{}
			}{
				{`{"owner":"a","team":"x"}`, map[string]interface{}{"owner": "a", "team": "x"}},
				{`{"owner":"b","team":"x"}`, map[string]interface{}{"owner": "b", "team": "x"}},
				// A key dropped from the metadata is sent as null, which is how Guardrails removes it.
				{`{"owner":"b"}`, map[string]interface{}{"owner": "b", "team": nil}},
				{`{}`, map[string]interface{}{"owner": nil}},
			}
			for _, step := range steps {
				config := widgetConfig(map[string]interface{}{"data": base["data"], arg: step.value})
				f.forget()
				if state, err = d.apply(state, config); err != nil {
					t.Fatalf("setting %s to %s: %s", arg, step.value, err)
				}
				requireOps(t, f, "updateResource")
				requireInput(t, f, "updateResource", map[string]interface{}{
					"id": state.ID, "parent": lifecycleParentID,
					"data": map[string]interface{}{"name": "w1"}, "metadata": step.want,
				})
				state = d.settled(state, config)
			}

			// Taking the argument out of the configuration removes every key it held.
			held := widgetConfig(map[string]interface{}{"data": base["data"], arg: `{"owner":"c","team":"y"}`})
			f.forget()
			if state, err = d.apply(state, held); err != nil {
				t.Fatalf("setting %s again: %s", arg, err)
			}
			state = d.settled(state, held)
			bare := widgetConfig(base)
			f.forget()
			if state, err = d.apply(state, bare); err != nil {
				t.Fatalf("removing %s: %s", arg, err)
			}
			requireInput(t, f, "updateResource", map[string]interface{}{
				"id": state.ID, "parent": lifecycleParentID,
				"data": map[string]interface{}{"name": "w1"}, "metadata": map[string]interface{}{"owner": nil, "team": nil},
			})
			if custom := f.object(state.ID)["turbot"].(map[string]interface{})["custom"]; custom != nil && len(custom.(map[string]interface{})) != 0 {
				t.Errorf("Guardrails still holds the metadata %v", custom)
			}
			d.settled(state, bare)
		})
	}
}

// Data and metadata each switch between the plain and the full form, and back.
func TestResourceSwitchBetweenPlainAndFull(t *testing.T) {
	for _, form := range []struct{ plain, full string }{{"data", "full_data"}, {"metadata", "full_metadata"}} {
		form := form
		t.Run(form.plain, func(t *testing.T) {
			c := platformCase(t, "turbot_resource")
			f := c.server(t)
			d := c.driver(t, f)
			other := map[string]interface{}{"data": `{"name":"w1"}`}
			if form.plain == "data" {
				other = map[string]interface{}{"metadata": `{"owner":"a"}`}
			}
			plain := widgetConfig(with(other, lifecycleChange{arg: form.plain, value: `{"k":"1"}`}))
			state, err := d.create(plain)
			if err != nil {
				t.Fatalf("create: %s", err)
			}
			state = d.settled(state, plain)

			full := widgetConfig(with(other, lifecycleChange{arg: form.full, value: `{"k":"2"}`}))
			f.forget()
			if state, err = d.apply(state, full); err != nil {
				t.Fatalf("switching %s to %s: %s", form.plain, form.full, err)
			}
			requireOps(t, f, "updateResource")
			if got := f.input("updateResource")[form.plain]; !jsonEqual(got, map[string]interface{}{"k": "2"}) {
				t.Errorf("switching to %s sent %v, want the new value", form.full, got)
			}
			state = d.settled(state, full)

			back := widgetConfig(with(other, lifecycleChange{arg: form.plain, value: `{"k":"3"}`}))
			f.forget()
			if state, err = d.apply(state, back); err != nil {
				t.Fatalf("switching %s to %s: %s", form.full, form.plain, err)
			}
			requireOps(t, f, "updateResource")
			if got := f.input("updateResource")[form.plain]; !jsonEqual(got, map[string]interface{}{"k": "3"}) {
				t.Errorf("switching to %s sent %v, want the new value", form.plain, got)
			}
			d.settled(state, back)
		})
	}
}

// Invalid JSON still fails, naming the argument, and nothing is sent. The argument is set in the state before, or new.
func TestResourceInvalidJSONNamesTheArgument(t *testing.T) {
	counterpart := map[string]string{"data": "full_data", "full_data": "data"}
	for _, arg := range []string{"data", "metadata", "full_data", "full_metadata"} {
		for _, setBefore := range []bool{false, true} {
			arg, setBefore := arg, setBefore
			name := arg + " new"
			if setBefore {
				name = arg + " set before"
			}
			t.Run(name, func(t *testing.T) {
				c := platformCase(t, "turbot_resource")
				f := c.server(t)
				d := c.driver(t, f)
				// Data is required by a create, so it is always in the state, in the form the argument is not.
				first := widgetConfig(map[string]interface{}{"data": `{"a":"1"}`})
				bad := map[string]interface{}{arg: `{"b":`}
				if other, isData := counterpart[arg]; isData {
					first = widgetConfig(map[string]interface{}{other: `{"a":"1"}`})
					if setBefore {
						first = widgetConfig(map[string]interface{}{arg: `{"a":"1"}`})
					}
				} else {
					bad["data"] = `{"a":"1"}`
					if setBefore {
						first[arg] = `{"b":"1"}`
					}
				}
				state, err := d.create(first)
				if err != nil {
					t.Fatalf("create: %s", err)
				}
				state = d.settled(state, first)
				f.forget()
				_, err = d.apply(state, widgetConfig(bad))
				if err == nil || !strings.Contains(err.Error(), "failed to unmarshal "+arg+":") {
					t.Fatalf("invalid JSON in %s must fail naming it, got %v", arg, err)
				}
				requireOps(t, f)
			})
		}
	}
}

// A file without content is created, renamed, moved, tagged and deleted.
func TestFileWithoutContent(t *testing.T) {
	c := platformCase(t, "turbot_file")
	f := c.server(t)
	d := c.driver(t, f)
	base := map[string]interface{}{"parent": lifecycleParentAka, "title": "notes"}
	state, err := d.create(base)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	requireInput(t, f, "createResource", map[string]interface{}{
		"parent": lifecycleParentAka, "type": lifecycleFileType,
		"data": map[string]interface{}{}, "metadata": map[string]interface{}{"title": "notes"},
	})

	rename := with(base, lifecycleChange{arg: "title", value: "notes 2"})
	f.forget()
	if state, err = d.apply(state, rename); err != nil {
		t.Fatalf("renaming a file without content: %s", err)
	}
	requireOps(t, f, "putResource")
	requireInput(t, f, "putResource", map[string]interface{}{
		"id": state.ID, "data": map[string]interface{}{}, "metadata": map[string]interface{}{"title": "notes 2"},
	})
	state = d.settled(state, rename)

	moved := with(rename, lifecycleChange{arg: "parent", value: lifecycleOtherParentAka})
	f.forget()
	if state, err = d.apply(state, moved); err != nil {
		t.Fatalf("moving a file without content: %s", err)
	}
	requireOps(t, f, "updateResource", "putResource")
	requireInput(t, f, "putResource", map[string]interface{}{
		"id": state.ID, "data": map[string]interface{}{}, "metadata": map[string]interface{}{"title": "notes 2"},
	})
	state = d.settled(state, moved)

	tagged := with(moved, lifecycleChange{arg: "tags", value: map[string]interface{}{"team": "ops"}})
	f.forget()
	if state, err = d.apply(state, tagged); err != nil {
		t.Fatalf("tagging a file without content: %s", err)
	}
	requireInput(t, f, "putResource", map[string]interface{}{
		"id": state.ID, "tags": map[string]interface{}{"team": "ops"},
		"data": map[string]interface{}{}, "metadata": map[string]interface{}{"title": "notes 2"},
	})
	state = d.settled(state, tagged)

	f.forget()
	if _, err = d.destroy(state); err != nil {
		t.Fatalf("delete: %s", err)
	}
	requireOps(t, f, "deleteResource")
}

// Content is added to a file that has none, and removed again: a put with no content empties the file.
func TestFileContentAddedAndRemoved(t *testing.T) {
	c := platformCase(t, "turbot_file")
	f := c.server(t)
	d := c.driver(t, f)
	base := map[string]interface{}{"parent": lifecycleParentAka, "title": "notes"}
	state, err := d.create(base)
	if err != nil {
		t.Fatalf("create: %s", err)
	}

	withContent := with(base, lifecycleChange{arg: "content", value: `{"a":1}`})
	f.forget()
	if state, err = d.apply(state, withContent); err != nil {
		t.Fatalf("adding content: %s", err)
	}
	requireInput(t, f, "putResource", map[string]interface{}{
		"id": state.ID, "data": map[string]interface{}{"a": 1}, "metadata": map[string]interface{}{"title": "notes"},
	})
	state = d.settled(state, withContent)

	f.forget()
	if state, err = d.apply(state, base); err != nil {
		t.Fatalf("removing content: %s", err)
	}
	requireInput(t, f, "putResource", map[string]interface{}{
		"id": state.ID, "data": map[string]interface{}{}, "metadata": map[string]interface{}{"title": "notes"},
	})
	if data, _ := f.object(state.ID)["data"]; data != nil && len(data.(map[string]interface{})) != 0 {
		t.Errorf("Guardrails still holds the content %v", data)
	}
	d.settled(state, base)
}

// Invalid JSON in a file's content still fails, naming the argument, and nothing is sent.
func TestFileInvalidContentNamesTheArgument(t *testing.T) {
	c := platformCase(t, "turbot_file")
	f := c.server(t)
	d := c.driver(t, f)
	base := map[string]interface{}{"parent": lifecycleParentAka, "title": "notes"}
	state, err := d.create(base)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	f.forget()
	_, err = d.apply(state, with(base, lifecycleChange{arg: "content", value: `{"a":`}))
	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal content:") {
		t.Fatalf("invalid JSON in content must fail naming it, got %v", err)
	}
	requireOps(t, f)
}
