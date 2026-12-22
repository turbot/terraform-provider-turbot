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
	return refuseChange(noun, false, args...)
}

// refuseChangeOnceHeld is refuseChangeInPlace for an argument Guardrails never returns, so that Terraform holds only what
// it was given (the external id of a profile). A change from one value to another is refused. Setting it where Terraform
// holds none, as after an import, is not: the plan shows it, the update sends nothing, and the value goes into state.
func refuseChangeOnceHeld(noun string, args ...string) schema.CustomizeDiffFunc {
	return refuseChange(noun, true, args...)
}

func refuseChange(noun string, allowFirstValue bool, args ...string) schema.CustomizeDiffFunc {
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
			if oldString == newString || (arg == "parent" && parentNamedByAka(d, newString)) || (allowFirstValue && oldString == "") {
				continue
			}
			return fmt.Errorf("%s cannot be changed on an existing %s: Guardrails has no way to update it (it is %q, and the "+
				"configuration asks for %q). Change it back to %q, or delete the %s and create a new one with the new value. "+
				"Nothing is replaced for you, because replacing it deletes it", arg, noun, oldString, newString, oldString, noun)
		}
		return nil
	}
}

// refuseUnheldValues is a CustomizeDiff for the arguments only Guardrails sets (they are optional and computed, so
// leaving them out plans no change). A configuration that gives one a value Guardrails does not hold is refused at plan
// time, on a new resource and on an existing one: no mutation Guardrails offers can send it, so an apply would report
// success, keep the old value and plan the same change again. A value equal to what Guardrails holds is no change.
func refuseUnheldValues(noun string, args ...string) schema.CustomizeDiffFunc {
	return func(d *schema.ResourceDiff, meta interface{}) error {
		for _, arg := range args {
			if !d.NewValueKnown(arg) {
				continue
			}
			oldValue, newValue := d.GetChange(arg)
			oldString, _ := oldValue.(string)
			newString, _ := newValue.(string)
			if newString == "" || newString == oldString {
				continue
			}
			if d.Id() == "" {
				return fmt.Errorf("%s cannot be set on a new %s: Guardrails fills it in itself and has no field to send it in. "+
					"Remove %s from the configuration", arg, noun, arg)
			}
			return fmt.Errorf("%s cannot be changed on an existing %s: Guardrails fills it in itself and has no field to send "+
				"it in (it holds %q, and the configuration asks for %q). Remove %s from the configuration, or set it to %q. "+
				"Nothing is replaced for you, because replacing it deletes it", arg, noun, oldString, newString, arg, oldString)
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

// setConfiguredBooleans puts each of these Boolean arguments in a create input when the configuration sets it, false
// included, and leaves it out when it does not. The argument is Optional and Computed with no default, so Guardrails
// keeps what it holds for one that is left out.
func setConfiguredBooleans(d *schema.ResourceData, input map[string]interface{}, args ...string) {
	for _, arg := range args {
		if value, set := d.GetOkExists(arg); set {
			input[strcase.ToLowerCamel(arg)] = value.(bool)
		}
	}
}

// setChangedBooleans puts each of these Boolean arguments in an update input when the plan changes it, false included,
// and leaves it out when it does not: Guardrails keeps what an update does not send, so an update of another argument
// never turns off a check that someone turned on in the console.
func setChangedBooleans(d *schema.ResourceData, input map[string]interface{}, args ...string) {
	for _, arg := range args {
		if d.HasChange(arg) {
			input[strcase.ToLowerCamel(arg)] = d.Get(arg).(bool)
		}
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

// What an update does with an argument that was removed from the configuration. Guardrails keeps what an update leaves
// out, and mapFromResourceData leaves out every argument that holds no value, so a removal reached nobody: Terraform
// reported it applied, Guardrails kept the old value, and the next plan showed the same change. A removal is either
// sent as the empty value Guardrails takes (clearedStrings, clearedFilter, clearedList, clearedTags, setMergedTags) or,
// where Guardrails ignores or rejects an empty value, refused at plan time (refuseRemoval).

// customizeDiffs runs each CustomizeDiff in turn and stops at the first error.
func customizeDiffs(funcs ...schema.CustomizeDiffFunc) schema.CustomizeDiffFunc {
	return func(d *schema.ResourceDiff, meta interface{}) error {
		for _, fn := range funcs {
			if err := fn(d, meta); err != nil {
				return err
			}
		}
		return nil
	}
}

// refuseRemoval is a CustomizeDiff that stops a plan which removes one of these arguments from an existing resource.
// Guardrails ignores an empty value for them (or rejects it), so an apply would report success, change nothing and
// plan the same removal again. Setting another value is not refused: that is sent. A new resource has nothing to
// remove, and an argument whose value is not yet known cannot be judged: the next plan, which knows it, does.
func refuseRemoval(noun string, args ...string) schema.CustomizeDiffFunc {
	return refuseRemovalUnlessReplaced(noun, nil, args...)
}

// refuseRemovalUnlessReplaced is refuseRemoval for a resource that has arguments which replace it when they change
// (replacedBy). A plan that replaces the resource creates it again without the argument, so nothing is kept and
// nothing is refused.
func refuseRemovalUnlessReplaced(noun string, replacedBy []string, args ...string) schema.CustomizeDiffFunc {
	return func(d *schema.ResourceDiff, meta interface{}) error {
		if d.Id() == "" {
			return nil
		}
		for _, arg := range replacedBy {
			if d.HasChange(arg) {
				return nil
			}
		}
		for _, arg := range args {
			if !d.NewValueKnown(arg) {
				continue
			}
			oldValue, newValue := d.GetChange(arg)
			oldString, _ := oldValue.(string)
			newString, _ := newValue.(string)
			if oldString != "" && newString == "" {
				return fmt.Errorf("%s cannot be removed once it is set on a %s: Guardrails ignores an empty value, so the %s would "+
					"keep %q and every plan would show the same change. Set a new value instead of removing it, or delete the %s "+
					"and create it again without %s", arg, noun, noun, oldString, noun, arg)
			}
		}
		return nil
	}
}

// clearedStrings puts "" in an input for each of these string arguments that the configuration no longer sets.
// Guardrails takes an empty string for them and clears the value.
func clearedStrings(d *schema.ResourceData, input map[string]interface{}, args ...string) {
	for _, arg := range args {
		if removed(d, arg) {
			input[strcase.ToLowerCamel(arg)] = ""
		}
	}
}

// clearedFilter puts null in an input for the filter of a smart folder that the configuration no longer sets.
func clearedFilter(d *schema.ResourceData, input map[string]interface{}) {
	if removed(d, "filter") {
		input["filter"] = nil
	}
}

// clearedList puts an empty list in an input for each of these list arguments that the configuration emptied or removed.
func clearedList(d *schema.ResourceData, input map[string]interface{}, args ...string) {
	for _, arg := range args {
		oldValue, newValue := d.GetChange(arg)
		oldList, _ := oldValue.([]interface{})
		newList, _ := newValue.([]interface{})
		if len(oldList) > 0 && len(newList) == 0 {
			input[strcase.ToLowerCamel(arg)] = []interface{}{}
		}
	}
}

// clearedTags puts an empty map in an input when every tag was removed. An update of a policy pack replaces the tags
// it holds with the ones it sends, and a map with no keys is not sent by mapFromResourceData.
func clearedTags(d *schema.ResourceData, input map[string]interface{}) {
	oldValue, newValue := d.GetChange("tags")
	oldTags, _ := oldValue.(map[string]interface{})
	newTags, _ := newValue.(map[string]interface{})
	if len(oldTags) > 0 && len(newTags) == 0 {
		input["tags"] = map[string]interface{}{}
	}
}

// removed is whether a string argument held a value and the configuration no longer sets one.
func removed(d *schema.ResourceData, arg string) bool {
	oldValue, newValue := d.GetChange(arg)
	oldString, _ := oldValue.(string)
	newString, _ := newValue.(string)
	return oldString != "" && newString == ""
}
