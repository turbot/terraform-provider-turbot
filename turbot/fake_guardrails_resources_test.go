package turbot

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Masterminds/semver"
)

// What the shared fake (fake_guardrails_test.go) adds for the folders, smart folders and policy packs, typed filters,
// watches, policy settings, control mutes, mods and attachments. Each follows the same rule as the rest of the fake: it
// keeps what a write sent and answers a read with the fields the document asks for. It computes only what Guardrails
// computes: an id, the build of an installed mod, and the list of attachments of a target.

// fakeMerge writes a map of values into obj. A value of null removes the key, as Guardrails does on an update.
func fakeMerge(obj map[string]interface{}, values interface{}) {
	m, _ := values.(map[string]interface{})
	for key, value := range m {
		if value == nil {
			delete(obj, key)
			continue
		}
		obj[key] = value
	}
}

// storeSpecial stores the writes that do not keep their input the way a resource does. It returns false for the rest.
// The caller holds f.mu.
func (f *fakeGuardrails) storeSpecial(call fakeCall, obj, meta, input map[string]interface{}) bool {
	switch call.Op {
	case "createProfile", "updateProfile":
		f.storeProfile(call, obj, meta, input)
	case "createSmartFolder", "updateSmartFolder":
		// A smart folder keeps its title in the turbot object and its filter as a list of one.
		for key, value := range input {
			if fakeKeepsWhenEmpty[call.Op][key] && fakeIsEmpty(value) {
				continue
			}
			switch key {
			case "id":
			case "parent":
				meta["parentId"] = f.resolve(fmt.Sprint(value))
			case "title", "tags", "akas":
				meta[key] = value
			case "filter":
				if value == nil {
					// A null removes the filter.
					delete(obj, "filters")
				} else {
					obj["filters"] = []interface{}{value}
				}
			default:
				obj[key] = value
			}
		}
	case "createTypedFilter", "updateTypedFilter":
		// A typed filter's type is the plain word, and an update merges tags: a key sent as null is removed.
		for key, value := range input {
			switch key {
			case "id":
			case "tags":
				tags, _ := meta["tags"].(map[string]interface{})
				if tags == nil {
					tags = map[string]interface{}{}
				}
				fakeMerge(tags, value)
				meta["tags"] = tags
			case "akas":
				meta[key] = value
			default:
				obj[key] = value
			}
		}
	case "createWatch", "updateWatch":
		for key, value := range input {
			switch key {
			case "id":
			case "resource":
				meta["resourceId"] = f.resolve(fmt.Sprint(value))
			case "favorite":
				meta["favoriteId"] = value
			case "action":
				obj["handler"] = map[string]interface{}{"action": value}
			default:
				obj[key] = value
			}
		}
	case "createPolicySetting", "updatePolicySetting":
		// A setting is read back as value and valueSource, the second being the YAML of the first.
		obj["default"] = true
		for key, value := range input {
			switch key {
			case "id":
			case "type":
				obj["type"] = map[string]interface{}{"uri": value}
			case "resource":
				meta["resourceId"] = f.resolve(fmt.Sprint(value))
			case "value":
				obj["secretValue"] = value
				obj["secretValueSource"] = fmt.Sprint(value) + "\n"
			case "valueSource":
				obj["secretValue"] = strings.TrimSuffix(fmt.Sprint(value), "\n")
				obj["secretValueSource"] = value
			default:
				obj[key] = value
			}
		}
	default:
		return false
	}
	return true
}

// handleMore answers the requests that are not a plain read, create, update or delete of one object. It returns false
// for a request it has no part in. The caller holds f.mu.
func (f *fakeGuardrails) handleMore(call fakeCall, root *fakeField, alias string) (map[string]interface{}, string, bool) {
	input, _ := call.Variables["input"].(map[string]interface{})
	switch call.Op {
	case "policyTypes":
		// Every policy type is installed, unless a test answers this itself.
		return map[string]interface{}{alias: map[string]interface{}{"items": []interface{}{
			map[string]interface{}{"modUri": "tmod:@turbot/test", "turbot": map[string]interface{}{"id": "900"}},
		}}}, "", true
	case "policySettingList":
		return map[string]interface{}{alias: map[string]interface{}{"items": []interface{}{}}}, "", true
	case "modVersionList":
		key := fmt.Sprint(call.Variables["orgName"]) + "/" + fmt.Sprint(call.Variables["modName"])
		items := []interface{}{}
		for _, v := range f.modVersions[key] {
			items = append(items, map[string]interface{}{"version": v, "status": "available"})
		}
		return map[string]interface{}{alias: map[string]interface{}{"items": items}}, "", true
	case "resourceList":
		var items []interface{}
		filters, _ := call.Variables["filter"].([]interface{})
		for _, id := range f.sortedIDs() {
			if len(filters) == 1 && f.matches(f.objects[id], fmt.Sprint(filters[0])) {
				items = append(items, fakeProject(f.objects[id], root.kids[0].kids))
			}
		}
		return map[string]interface{}{alias: map[string]interface{}{"items": items}}, "", true
	case "policyPack":
		obj := f.objects[f.resolve(fmt.Sprint(call.Variables["id"]))]
		if obj == nil {
			return nil, fakeNotFound, true
		}
		return map[string]interface{}{alias: fakeProject(obj, root.kids)}, "", true
	case "control":
		id := f.resolve(strings.Trim(controlArgument(call.Query), `"' `))
		obj := f.objects[id]
		if obj == nil {
			return nil, fakeNotFound, true
		}
		return map[string]interface{}{alias: fakeProject(obj, root.kids)}, "", true
	case "muteControl", "unmuteControl":
		// A control is named by its id, or by the resource it is on and its type. Never all three, and an unmute
		// takes the id alone.
		named := 0
		for _, key := range []string{"id", "resource", "controlType"} {
			if input[key] != nil {
				named++
			}
		}
		byID := input["id"] != nil && named == 1
		byType := input["id"] == nil && input["resource"] != nil && input["controlType"] != nil
		if call.Op == "unmuteControl" && !byID {
			return nil, "the control is named by its id", true
		}
		if !byID && !byType {
			return nil, "the control is named by its id, or by its resource and control type", true
		}
		var id string
		if byID {
			id = f.resolve(fmt.Sprint(input["id"]))
		} else {
			// A control is also named by the resource it is on and its type.
			id = f.controlOf(fmt.Sprint(input["resource"]), fmt.Sprint(input["controlType"]))
		}
		obj := f.objects[id]
		if obj == nil {
			return nil, fakeNotFound, true
		}
		if call.Op == "unmuteControl" {
			obj["mute"] = nil
		} else {
			// Guardrails keeps the note a mute leaves out and clears the end date and the states it leaves out.
			old, _ := obj["mute"].(map[string]interface{})
			mute := map[string]interface{}{}
			if note, ok := old["note"]; ok {
				mute["note"] = note
			}
			for _, key := range []string{"note", "toTimestamp", "untilStates"} {
				if value, ok := input[key]; ok {
					mute[key] = value
				}
			}
			obj["mute"] = mute
		}
		return map[string]interface{}{alias: fakeProject(obj, root.kids)}, "", true
	case "installMod":
		return f.installMod(input, root, alias)
	case "uninstallMod":
		id := f.resolve(fmt.Sprint(input["id"]))
		if f.objects[id] == nil {
			return nil, fakeNotFound, true
		}
		delete(f.objects, id)
		return map[string]interface{}{alias: map[string]interface{}{"success": true}}, "", true
	case "attachSmartFolders", "detachSmartFolders":
		target := f.objects[f.resolve(fmt.Sprint(input["resource"]))]
		if target == nil {
			return nil, fakeNotFound, true
		}
		pack := f.resolve(fmt.Sprint(input["smartFolders"]))
		if f.objects[pack] == nil {
			return nil, fakeNotFound, true
		}
		if f.attachmentsLost > 0 && call.Op == "attachSmartFolders" {
			// A write that was reported as done and was overwritten by another one.
			f.attachmentsLost--
			return map[string]interface{}{alias: map[string]interface{}{"turbot": map[string]interface{}{"id": pack}}}, "", true
		}
		if f.detachesLost > 0 && call.Op == "detachSmartFolders" {
			f.detachesLost--
			return map[string]interface{}{alias: map[string]interface{}{"turbot": map[string]interface{}{"id": pack}}}, "", true
		}
		old := fakeList(target["attachedSmartFolders"])
		var kept []interface{}
		for _, id := range fakeList(target["attachedSmartFolders"]) {
			if id != pack {
				kept = append(kept, id)
			}
		}
		if call.Op == "attachSmartFolders" {
			kept = append(kept, pack)
		}
		target["attachedSmartFolders"] = kept
		if f.attachmentLag > 0 {
			// The list is not at once consistent: the next reads still see the list as it was.
			meta, _ := target["turbot"].(map[string]interface{})
			f.hiddenLists[fmt.Sprint(meta["id"])] = hiddenList{list: old, reads: f.attachmentLag}
		}
		return map[string]interface{}{alias: map[string]interface{}{"turbot": map[string]interface{}{"id": pack}}}, "", true
	}
	if !call.Mutation {
		for _, kid := range root.kids {
			if kid.name == "attachedSmartFolders" {
				return f.readAttachments(call, root, alias)
			}
		}
		// A read of a mod's build, while the install is still being built, sees the old build.
		if obj := f.objects[f.resolve(fmt.Sprint(call.Variables["id"]))]; obj != nil && strings.Contains(call.Query, `"build"`) {
			meta, _ := obj["turbot"].(map[string]interface{})
			id := fmt.Sprint(meta["id"])
			if f.staleBuildReads[id] > 0 {
				f.staleBuildReads[id]--
				stale := map[string]interface{}{}
				for key, value := range obj {
					stale[key] = value
				}
				stale["build"] = obj["staleBuild"]
				return map[string]interface{}{alias: fakeProject(stale, root.kids)}, "", true
			}
		}
	}
	return nil, "", false
}

// controlArgument is what the document gives control( ... ): the id, written id: "..." by the resource and by the data source.
func controlArgument(query string) string {
	open := strings.Index(query, "control(")
	if open < 0 {
		return ""
	}
	rest := query[open+len("control("):]
	end := strings.Index(rest, ")")
	if end < 0 {
		return ""
	}
	arg := strings.TrimSpace(rest[:end])
	arg = strings.TrimSpace(strings.TrimPrefix(arg, "id:"))
	return arg
}

func fakeList(v interface{}) []interface{} {
	list, _ := v.([]interface{})
	return list
}

func (f *fakeGuardrails) sortedIDs() []string {
	var ids []string
	for id := range f.objects {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// matches is the filter the shadow resource sends: aka:<aka>, title:<title> or id:<id>. Anything else matches nothing.
func (f *fakeGuardrails) matches(obj map[string]interface{}, filter string) bool {
	parts := strings.SplitN(filter, ":", 2)
	if len(parts) != 2 {
		return false
	}
	meta, _ := obj["turbot"].(map[string]interface{})
	switch parts[0] {
	case "id":
		return meta["id"] == parts[1]
	case "title":
		return obj["title"] == parts[1] || meta["title"] == parts[1]
	case "aka":
		for _, aka := range fakeList(meta["akas"]) {
			if aka == parts[1] {
				return true
			}
		}
	}
	return false
}

// readAttachments answers resource(id:) { attachedSmartFolders { paging { next } items { turbot { id akas } } } }.
func (f *fakeGuardrails) readAttachments(call fakeCall, root *fakeField, alias string) (map[string]interface{}, string, bool) {
	target := f.objects[f.resolve(fmt.Sprint(call.Variables["id"]))]
	if target == nil {
		if strings.Contains(call.Query, "RETURN_NULL") {
			return map[string]interface{}{alias: nil}, "", true
		}
		return nil, fakeNotFound, true
	}
	list := fakeList(target["attachedSmartFolders"])
	targetMeta, _ := target["turbot"].(map[string]interface{})
	if hidden, ok := f.hiddenLists[fmt.Sprint(targetMeta["id"])]; ok && hidden.reads > 0 {
		hidden.reads--
		f.hiddenLists[fmt.Sprint(targetMeta["id"])] = hidden
		list = hidden.list
	}
	var items []interface{}
	for _, id := range list {
		if pack := f.objects[fmt.Sprint(id)]; pack != nil {
			items = append(items, map[string]interface{}{"turbot": pack["turbot"]})
		}
	}
	paging := map[string]interface{}{"next": nil}
	return map[string]interface{}{alias: map[string]interface{}{"attachedSmartFolders": map[string]interface{}{"items": items, "paging": paging}}}, "", true
}

// installMod installs or upgrades a mod: the highest available version the requested range allows, in a new build. The
// build shows up in a read only after staleBuildReads reads.
func (f *fakeGuardrails) installMod(input map[string]interface{}, root *fakeField, alias string) (map[string]interface{}, string, bool) {
	org, mod := fmt.Sprint(input["org"]), fmt.Sprint(input["mod"])
	constraint, err := semver.NewConstraint(fmt.Sprint(input["version"]))
	if err != nil {
		return nil, "Bad Request: the version " + fmt.Sprint(input["version"]) + " is not a range", true
	}
	var best *semver.Version
	for _, v := range f.modVersions[org+"/"+mod] {
		version, err := semver.NewVersion(v)
		if err == nil && constraint.Check(version) && (best == nil || version.GreaterThan(best)) {
			best = version
		}
	}
	if best == nil {
		return nil, "Not Found: no version of " + org + "/" + mod + " satisfies " + fmt.Sprint(input["version"]), true
	}
	aka := "tmod:@" + org + "/" + mod
	id := f.akas[aka]
	f.builds++
	build := fmt.Sprintf("build-%d", f.builds)
	obj := f.objects[id]
	if obj == nil {
		id = f.newID()
		obj = map[string]interface{}{"turbot": map[string]interface{}{
			"id": id, "parentId": f.resolve(fmt.Sprint(input["parent"])), "akas": []interface{}{aka},
		}}
		f.objects[id] = obj
		f.akas[aka] = id
	}
	obj["staleBuild"] = obj["build"]
	obj["version"] = best.String()
	obj["build"] = build
	f.staleBuildReads[id] = f.staleReads
	return map[string]interface{}{alias: map[string]interface{}{"turbot": obj["turbot"], "build": build}}, "", true
}

// hiddenList is an attachment list as it was before a write, which reads keep seeing for a few more reads.
type hiddenList struct {
	list  []interface{}
	reads int
}

// set puts a value on a stored object, as a person would in the console, behind the provider's back.
func (f *fakeGuardrails) set(id, key string, value interface{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	obj := f.objects[f.resolve(id)]
	if obj == nil {
		f.t.Fatalf("fake Guardrails: set %s on %s: no such object", key, id)
	}
	obj[key] = value
}

// controlOf is the id of the control of a type on a resource, or "". The type is named by its uri or by its id.
func (f *fakeGuardrails) controlOf(resource, controlType string) string {
	resourceID := f.resolve(resource)
	types := map[string]bool{controlType: true}
	if named := f.objects[f.resolve(controlType)]; named != nil {
		meta, _ := named["turbot"].(map[string]interface{})
		for _, aka := range fakeList(meta["akas"]) {
			types[fmt.Sprint(aka)] = true
		}
	}
	for _, id := range f.sortedIDs() {
		obj := f.objects[id]
		meta, _ := obj["turbot"].(map[string]interface{})
		kind, _ := obj["type"].(map[string]interface{})
		if meta["resourceId"] == resourceID && types[fmt.Sprint(kind["uri"])] {
			return id
		}
	}
	return ""
}
