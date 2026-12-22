package turbot

import "fmt"

// What the shared fake (fake_guardrails_test.go) does for a profile, as Guardrails 5.61 does.
//
//   - The generic createResource and updateResource are refused for a profile, with the words Guardrails uses. The generic
//     deleteResource is taken, as it is for a profile and a directory.
//   - createProfile makes every profile Active, whatever status it is sent, and stores no field for the external id: a
//     read of the profile returns none. In a directory it also gives the profile the aka a local directory gives it.
//   - createProfile for a profile id the directory already holds updates that profile and makes it Active.
//   - updateProfile ignores an empty picture, as the update of a directory ignores an empty description.

const (
	fakeProfileType      = "tmod:@turbot/turbot-iam#/resource/types/profile"
	fakeExternalIdAkaFmt = "urn:turbot:turbot-iam:profile:externalId:%s"
)

// refusesIdentityWrite is what Guardrails 5.61 answers a generic write of a profile with, or "" for any other request.
// The caller holds f.mu.
func (f *fakeGuardrails) refusesIdentityWrite(call fakeCall) string {
	input, _ := call.Variables["input"].(map[string]interface{})
	switch call.Op {
	case "createResource":
		if input["type"] == fakeProfileType {
			return "Bad Request: Use createProfile to create a profile: the generic resource mutations cannot create an identity resource"
		}
	case "updateResource":
		if obj := f.objects[f.resolve(fmt.Sprint(input["id"]))]; obj != nil && fakeTypeURI(obj) == fakeProfileType {
			return "Bad Request: Use updateProfile to update a profile: the generic resource mutations cannot update an identity resource"
		}
	}
	return ""
}

// profileIn is the id of the profile the directory of a createProfile already holds for its profile id, or "". The
// caller holds f.mu.
func (f *fakeGuardrails) profileIn(call fakeCall) string {
	input, _ := call.Variables["input"].(map[string]interface{})
	directory := f.resolve(fmt.Sprint(input["directory"]))
	for _, id := range f.sortedIDs() {
		obj := f.objects[id]
		meta, _ := obj["turbot"].(map[string]interface{})
		if fakeTypeURI(obj) == fakeProfileType && meta["parentId"] == directory && obj["profileId"] == input["profileId"] {
			return id
		}
	}
	return ""
}

// storeProfile keeps what createProfile and updateProfile sent. The caller holds f.mu.
func (f *fakeGuardrails) storeProfile(call fakeCall, obj, meta, input map[string]interface{}) {
	obj["type"] = map[string]interface{}{"uri": fakeProfileType}
	for key, value := range input {
		if fakeKeepsWhenEmpty[call.Op][key] && fakeIsEmpty(value) {
			continue
		}
		switch key {
		case "id":
		case "directory":
			meta["parentId"] = f.resolve(fmt.Sprint(value))
		case "status":
			// The enum goes in and the word comes out. createProfile makes the profile Active whatever it is sent.
			obj["status"] = map[string]string{"ACTIVE": "Active", "INACTIVE": "Inactive"}[fmt.Sprint(value)]
			if call.Op == "createProfile" {
				obj["status"] = "Active"
			}
		case "externalId":
			// Not stored as a field. A profile in a local directory has an aka made from it.
			if external := fmt.Sprint(value); external != "" {
				akas, _ := meta["akas"].([]interface{})
				meta["akas"] = append(akas, externalIdAka(external))
			}
		default:
			obj[key] = value
		}
	}
}

// externalIdAka is the aka a profile with this external id has.
func externalIdAka(external string) string {
	return fmt.Sprintf(fakeExternalIdAkaFmt, external)
}
