package turbot

import (
	"fmt"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/iancoleman/strcase"
)

// What an update does with an argument, so that a plan which Terraform shows as a change is a change Guardrails gets.
// A change the update cannot send is refused at plan time (refuseChangeInPlace). A Boolean that is false is sent as
// false (setBooleans). A tag that is gone is sent as null (setMergedTags).

// refuseChangeInPlace is a CustomizeDiff that stops a plan which changes one of these arguments of an existing
// resource. Guardrails has no field to update them with, so an apply would report success, change nothing and plan the
// same change again. Nothing is replaced for the person: replacing a directory deletes it. A new resource, and one an
// import has just read, plan as they always did, because the value is sent on create and read back.
func refuseChangeInPlace(noun string, args ...string) schema.CustomizeDiffFunc {
	return func(d *schema.ResourceDiff, meta interface{}) error {
		if d.Id() == "" {
			return nil
		}
		for _, arg := range args {
			// A value that is not yet known (the id of something made in the same apply) cannot be compared: the next
			// plan, which knows it, refuses the change if it is one.
			if !d.NewValueKnown(arg) {
				continue
			}
			oldValue, newValue := d.GetChange(arg)
			oldString, _ := oldValue.(string)
			newString, _ := newValue.(string)
			if oldString == newString || (arg == "parent" && parentNamedByAka(d, newString)) {
				continue
			}
			return fmt.Errorf("%s cannot be changed on an existing %s: Guardrails has no way to update it (it is %q, and the "+
				"configuration asks for %q). Change it back to %q, or delete the %s and create a new one with the new value. "+
				"Nothing is replaced for you, because replacing it deletes it", arg, noun, oldString, newString, oldString, noun)
		}
		return nil
	}
}

// parentNamedByAka is whether the parent in the configuration is an aka of the parent in state: the state holds the
// id, the configuration holds the aka, and that is no change (suppressIfAkaMatches says the same for the diff).
func parentNamedByAka(d *schema.ResourceDiff, parent string) bool {
	akas, _ := d.Get("parent_akas").([]interface{})
	for _, aka := range akas {
		if aka == parent {
			return true
		}
	}
	return false
}

// setBooleans puts each of these Boolean arguments in an input as it is, false included. mapFromResourceData leaves a
// false out, because it reads each argument with GetOk, and Guardrails then keeps the old value.
func setBooleans(d *schema.ResourceData, input map[string]interface{}, args ...string) {
	for _, arg := range args {
		input[strcase.ToLowerCamel(arg)] = d.Get(arg).(bool)
	}
}

// setMergedTags puts the tags an update must send in an input: Guardrails merges them into the ones it holds, so a tag
// dropped from the configuration goes as null (mergedTagsUpdate). With no tags before or after, none is sent.
func setMergedTags(d *schema.ResourceData, input map[string]interface{}) {
	delete(input, "tags")
	if tags := mergedTagsUpdate(d); len(tags) > 0 {
		input["tags"] = tags
	}
}
