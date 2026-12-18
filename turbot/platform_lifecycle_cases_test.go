package turbot

// The resources that fit the lifecycle table and are not about who can sign in: folders, resources, files, smart
// folders and policy packs, typed filters, watches and policy settings. What each sends today.

const (
	lifecycleOtherParentID  = "101"
	lifecycleOtherParentAka = "tmod:@turbot/turbot#/folder/other"
	lifecycleFolderType     = "tmod:@turbot/turbot#/resource/types/folder"
	lifecycleFileType       = "tmod:@turbot/turbot#/resource/types/file"
	lifecycleWidgetType     = "tmod:@turbot/test#/resource/types/widget"
	lifecycleSettingType    = "tmod:@turbot/test#/policy/types/widgetSize"
	lifecycleAction         = "tmod:@turbot/test#/action/types/notify"
)

// platformFixtures puts a second folder on the server, for a resource that can move.
func platformFixtures(f *fakeGuardrails) {
	f.add(map[string]interface{}{
		"type":   map[string]interface{}{"uri": lifecycleFolderType},
		"turbot": map[string]interface{}{"id": lifecycleOtherParentID, "akas": []interface{}{lifecycleOtherParentAka}},
	})
}

func platformLifecycleCases() []lifecycleCase {
	tags := map[string]interface{}{"team": "ops"}
	moreTags := map[string]interface{}{"team": "platform", "env": "prod"}
	akas := []interface{}{"tmod:@turbot/test#/first"}
	moreAkas := []interface{}{"tmod:@turbot/test#/first", "tmod:@turbot/test#/second"}
	return []lifecycleCase{
		{
			resource: "turbot_folder",
			create:   "createResource", update: "updateResource", delete: "deleteResource", deleteKey: "id",
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "Ops", "description": "Operations", "tags": tags, "akas": akas,
			},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "type": lifecycleFolderType, "tags": tags, "akas": akas,
				"data": map[string]interface{}{"title": "Ops", "description": "Operations"},
			},
			changes: []lifecycleChange{
				sentData("title", "Ops 2"), sentData("description", "Operations 2"), sent("tags", moreTags), sent("akas", moreAkas),
			},
			updateInput: map[string]interface{}{
				"parent": lifecycleParentID, "tags": moreTags, "akas": moreAkas,
				"data": map[string]interface{}{"title": "Ops 2", "description": "Operations 2"},
			},
			// Guardrails keeps the akas an update leaves out, and takes an empty list. The description of a folder is not
			// here: removing it plans no change.
			removals: []lifecycleRemoval{{arg: "akas", sent: "akas", want: []interface{}{}}},
		},
		{
			resource: "turbot_resource",
			create:   "createResource", update: "updateResource", delete: "deleteResource", deleteKey: "id",
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "type": lifecycleWidgetType, "data": `{"name":"w1","size":1}`,
				"metadata": `{"owner":"a"}`, "tags": tags, "akas": akas,
			},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "type": lifecycleWidgetType, "tags": tags, "akas": akas,
				"data": map[string]interface{}{"name": "w1", "size": 1}, "metadata": map[string]interface{}{"owner": "a"},
			},
			changes: []lifecycleChange{
				{arg: "data", value: `{"name":"w1","size":2,"color":"red"}`, sent: "data.color", want: "red"},
				// A key dropped from the data is sent as null, which is how Guardrails removes it.
				{arg: "data", value: `{"name":"w1","size":2}`, sent: "data.color", want: nil},
				{arg: "metadata", value: `{"owner":"b"}`, sent: "metadata.owner", want: "b"},
				sent("tags", moreTags), sent("akas", moreAkas),
			},
			updateInput: map[string]interface{}{
				"parent": lifecycleParentID, "tags": moreTags, "akas": moreAkas,
				"data": map[string]interface{}{"name": "w1", "size": 2}, "metadata": map[string]interface{}{"owner": "b"},
			},
			replace: map[string]interface{}{"type": "tmod:@turbot/test#/resource/types/gadget"},
			// An import reads the resource without a data or metadata in the configuration, so it sets neither, and an
			// import has no configured akas to read back.
			notRead: []string{"data", "metadata", "akas"},
			skip: map[string]string{
				"full_data":     "the same code as data, read whole: TestResourceFullDataAndMetadata",
				"full_metadata": "the same code as metadata, read whole: TestResourceFullDataAndMetadata",
			},
		},
		{
			resource: "turbot_file",
			create:   "createResource", update: "putResource", delete: "deleteResource", deleteKey: "id",
			fixtures: platformFixtures,
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "notes", "description": "n", "content": `{"a":1}`, "tags": tags, "akas": akas,
			},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "type": lifecycleFileType, "tags": tags, "akas": akas,
				"data": map[string]interface{}{"a": 1}, "metadata": map[string]interface{}{"title": "notes", "description": "n"},
			},
			changes: []lifecycleChange{
				{arg: "title", value: "notes 2", sent: "metadata.title", want: "notes 2"},
				{arg: "description", value: "n2", sent: "metadata.description", want: "n2"},
				// A put replaces the content: b is new and a is gone.
				{arg: "content", value: `{"b":"x"}`, sent: "data.b", want: "x"},
				sent("tags", moreTags), sent("akas", moreAkas),
				// Moving the file updates the parent first, then puts the content, which does not carry the parent.
				{
					arg: "parent", value: lifecycleOtherParentAka, sent: "metadata.title", want: "notes 2",
					also: "updateResource", alsoInput: map[string]interface{}{"parent": lifecycleOtherParentAka, "data": map[string]interface{}{}},
				},
			},
			updateInput: map[string]interface{}{
				"tags": moreTags, "akas": moreAkas, "data": map[string]interface{}{"b": "x"},
				"metadata": map[string]interface{}{"title": "notes 2", "description": "n2"},
			},
			// An import has no configured akas to read back, and tags come from the import's own read of the resource.
			notRead: []string{"akas"},
		},
		{
			resource: "turbot_smart_folder",
			create:   "createSmartFolder", update: "updateSmartFolder", delete: "deleteResource", deleteKey: "id",
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "sf", "description": "d", "filter": "title:a", "akas": akas,
			},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "sf", "description": "d", "filter": "title:a", "akas": akas,
			},
			changes: []lifecycleChange{
				sent("title", "sf 2"), sent("description", "d2"), sent("filter", "title:b"), sent("akas", moreAkas),
			},
			updateInput: map[string]interface{}{"title": "sf 2", "description": "d2", "filter": "title:b", "akas": moreAkas},
			// Guardrails has no field to update the parent with.
			refused:     map[string]interface{}{"parent": lifecycleOtherParentAka},
			removals:    []lifecycleRemoval{{arg: "filter", sent: "filter", want: nil}},
			unremovable: []string{"description"},
		},
		{
			resource: "turbot_policy_pack",
			create:   "createSmartFolder", update: "updateSmartFolder", delete: "deleteSmartFolder", deleteKey: "id",
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "pack", "description": "d", "filter": "title:a", "tags": tags, "akas": akas,
			},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "pack", "description": "d", "filter": "title:a", "tags": tags, "akas": akas,
			},
			changes: []lifecycleChange{
				sent("title", "pack 2"), sent("description", "d2"), sent("filter", "title:b"), sent("tags", moreTags), sent("akas", moreAkas),
			},
			updateInput: map[string]interface{}{
				"title": "pack 2", "description": "d2", "filter": "title:b", "tags": moreTags, "akas": moreAkas,
			},
			// Guardrails has no field to update the parent with.
			refused:     map[string]interface{}{"parent": lifecycleOtherParentAka},
			unremovable: []string{"description"},
		},
		{
			resource: "turbot_typed_filter", read: "typedFilter",
			create: "createTypedFilter", update: "updateTypedFilter", delete: "deleteTypedFilter", deleteKey: "id",
			config: map[string]interface{}{
				"title": "tf", "description": "d", "filter": "title:a", "type": "Account", "tags": tags, "akas": akas,
			},
			createInput: map[string]interface{}{
				"title": "tf", "description": "d", "filter": "title:a", "type": "Account", "tags": tags, "akas": akas,
			},
			changes: []lifecycleChange{
				sent("title", "tf 2"), sent("description", "d2"), sent("filter", "title:b"),
				// Tags are merged by the server, so a key dropped from the configuration is sent as null.
				{arg: "tags", value: map[string]interface{}{"env": "prod"}, sent: "tags", want: map[string]interface{}{"team": nil, "env": "prod"}},
				sent("akas", moreAkas),
			},
			updateInput: map[string]interface{}{
				"title": "tf 2", "description": "d2", "filter": "title:b", "tags": map[string]interface{}{"env": "prod"}, "akas": moreAkas,
			},
			replace: map[string]interface{}{"type": "Resource"},
		},
		{
			resource: "turbot_watch", read: "watch",
			create: "createWatch", update: "updateWatch", delete: "deleteWatch", deleteKey: "id",
			config: map[string]interface{}{
				"resource": lifecycleParentID, "action": lifecycleAction, "filters": []interface{}{"title:a"},
			},
			createInput: map[string]interface{}{
				"resource": lifecycleParentID, "action": lifecycleAction, "filters": []interface{}{"title:a"},
			},
			changes: []lifecycleChange{
				sent("action", "tmod:@turbot/test#/action/types/page"), sent("filters", []interface{}{"title:a", "title:b"}), sent("favorite", "fav-1"),
			},
			updateInput: map[string]interface{}{
				"action": "tmod:@turbot/test#/action/types/page", "filters": []interface{}{"title:a", "title:b"}, "favorite": "fav-1",
			},
			replace: map[string]interface{}{"resource": lifecycleOtherParentID},
			skip: map[string]string{
				"description": "deprecated, and ignored: TestWatchIgnoresDeprecatedArguments",
				"handler":     "deprecated, and ignored: TestWatchIgnoresDeprecatedArguments",
			},
		},
		{
			resource: "turbot_policy_setting", read: "policySetting",
			create: "createPolicySetting", update: "updatePolicySetting", delete: "deletePolicySetting", deleteKey: "id",
			config: map[string]interface{}{
				"type": lifecycleSettingType, "resource": lifecycleParentAka, "value": "small", "note": "first",
				"valid_from_timestamp": "2030-01-01T00:00:00Z", "valid_to_timestamp": "2031-01-01T00:00:00Z",
			},
			createInput: map[string]interface{}{
				"type": lifecycleSettingType, "resource": lifecycleParentAka, "value": "small", "precedence": "REQUIRED", "note": "first",
				"validFromTimestamp": "2030-01-01T00:00:00Z", "validToTimestamp": "2031-01-01T00:00:00Z",
			},
			changes: []lifecycleChange{
				sent("value", "medium"), sent("precedence", "RECOMMENDED"), sent("note", "second"),
				sent("valid_from_timestamp", "2030-02-01T00:00:00Z"), sent("valid_to_timestamp", "2031-02-01T00:00:00Z"),
			},
			updateInput: map[string]interface{}{
				"value": "medium", "precedence": "RECOMMENDED", "note": "second",
				"validFromTimestamp": "2030-02-01T00:00:00Z", "validToTimestamp": "2031-02-01T00:00:00Z",
			},
			replace: map[string]interface{}{
				"type": "tmod:@turbot/test#/policy/types/other", "resource": lifecycleOtherParentAka, "pgp_key": "keybase:someone",
			},
			skip: map[string]string{
				"template":       "a setting holds a value or a template: TestPolicySettingTemplateLifecycle",
				"template_input": "a setting holds a value or a template: TestPolicySettingTemplateLifecycle",
			},
		},
		{
			// The mute of a control that Guardrails already has: nothing is created, and the delete unmutes.
			resource: "turbot_control_mute", read: "control", existing: lifecycleControlID, keepsObject: true,
			fixtures: controlFixtures,
			create:   "muteControl", update: "muteControl", delete: "unmuteControl", deleteKey: "id",
			config: map[string]interface{}{
				"control_id": lifecycleControlID, "note": "first", "to_timestamp": "2030-01-01T00:00:00.000Z", "until_states": []interface{}{"alarm"},
			},
			createInput: map[string]interface{}{
				"id": lifecycleControlID, "note": "first", "toTimestamp": "2030-01-01T00:00:00.000Z", "untilStates": []interface{}{"alarm"},
			},
			changes: []lifecycleChange{
				sent("note", "second"), sent("to_timestamp", "2031-01-01T00:00:00.000Z"), sent("until_states", []interface{}{"error", "alarm"}),
			},
			updateInput: map[string]interface{}{
				"note": "second", "toTimestamp": "2031-01-01T00:00:00.000Z", "untilStates": []interface{}{"error", "alarm"},
			},
			// A change of the control, its resource or its control type replaces the mute: the old control is unmuted.
			replace: map[string]interface{}{
				"control_id": "999", "resource": lifecycleOtherParentAka, "control_type": "tmod:@turbot/test#/control/types/other",
			},
		},
		{
			resource: "turbot_mod", setup: fastRetries, fixtures: modFixtures, updateHasNoID: true,
			create: "installMod", update: "installMod", delete: "uninstallMod", deleteKey: "id",
			config: map[string]interface{}{"parent": lifecycleParentAka, "org": "turbot", "mod": "test-mod", "version": "5.0.0"},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "org": "turbot", "mod": "test-mod", "version": "5.0.0",
			},
			changes: []lifecycleChange{sent("version", "5.0.1")},
			updateInput: map[string]interface{}{
				"parent": lifecycleParentID, "org": "turbot", "mod": "test-mod", "version": "5.0.1",
			},
			replace: map[string]interface{}{"parent": lifecycleOtherParentAka, "org": "other", "mod": "other-mod"},
			// An import has no configuration to read the version range from.
			notRead: []string{"version"},
		},
	}
}
