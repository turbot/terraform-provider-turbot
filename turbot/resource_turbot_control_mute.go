package turbot

import (
	"fmt"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"github.com/turbot/terraform-provider-turbot/errors"
)

func resourceTurbotControlMute() *schema.Resource {
	return &schema.Resource{
		Create:        resourceTurbotControlMuteCreate,
		Read:          resourceTurbotControlMuteRead,
		Update:        resourceTurbotControlMuteUpdate,
		Delete:        resourceTurbotControlMuteDelete,
		CustomizeDiff: resourceTurbotControlMuteCustomizeDiff,
		Importer: &schema.ResourceImporter{
			State: resourceTurbotControlMuteImport,
		},
		Schema: map[string]*schema.Schema{
			"control_id": {
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
				Description: "The ID or AKA of the control to mute. Changing it replaces the mute: the old control is unmuted.",
			},
			"resource": {
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
				Description: "The ID or AKA of the resource where the control is available. Changing it replaces the mute.",
			},
			"control_type": {
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
				Description: "The ID or AKA of the control type to be muted. Changing it replaces the mute.",
			},
			"note": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "An optional note explaining the reason for muting the control.",
			},
			"to_timestamp": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "The timestamp specifying when the mute should end, in ISO 8601 format.",
			},
			"until_states": {
				Type:        schema.TypeList,
				Optional:    true,
				Description: "A list of control states specifying where the mute will not apply.",
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"state": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The current state of the control.",
			},
		},
	}
}

// Each mute builds its own input from its own configuration. Nothing is shared between two mutes, so the order they
// run in, and how many run at once, changes nothing they send.

// controlMuteCreateInput is what a new mute sends: the control by its id, or by the resource it is on and its type,
// never both, then whatever the configuration sets.
func controlMuteCreateInput(d *schema.ResourceData) (map[string]interface{}, error) {
	input := map[string]interface{}{}
	if id := d.Get("control_id").(string); id != "" {
		input["id"] = id
	} else {
		resource := d.Get("resource").(string)
		controlType := d.Get("control_type").(string)
		if resource == "" || controlType == "" {
			return nil, fmt.Errorf("%s", controlMuteTargetMessage)
		}
		input["resource"] = resource
		input["controlType"] = controlType
	}
	if note := d.Get("note").(string); note != "" {
		input["note"] = note
	}
	controlMuteSetEndAndStates(d, input)
	return input, nil
}

const controlMuteTargetMessage = "set control_id, or both resource and control_type: a mute needs the control it mutes"

// controlMuteSetEndAndStates adds the end date and the states when the configuration sets them. Guardrails clears an
// end date or a list of states a mute leaves out, so leaving one out is how it is removed.
func controlMuteSetEndAndStates(d *schema.ResourceData, input map[string]interface{}) {
	if value, ok := d.GetOk("to_timestamp"); ok {
		input["toTimestamp"] = value
	}
	if value, ok := d.GetOk("until_states"); ok {
		input["untilStates"] = value
	}
}

// controlMuteUpdateInput is what an update of a mute sends: the control by its id, and the whole of what the
// configuration sets. Guardrails keeps a note a mute leaves out, so a removed note is sent empty.
func controlMuteUpdateInput(d *schema.ResourceData) map[string]interface{} {
	input := map[string]interface{}{
		"id":   controlMuteID(d),
		"note": d.Get("note").(string),
	}
	controlMuteSetEndAndStates(d, input)
	return input
}

// controlMuteID is the control a mute is on.
func controlMuteID(d *schema.ResourceData) string {
	if id := d.Get("control_id").(string); id != "" {
		return id
	}
	// An import knows only the id.
	return d.Id()
}

// setControlMuteState writes what Guardrails holds for a mute into state. A resource or a control type the person
// named stays as they named it (an aka or an id), so the plan does not offer to change it.
func setControlMuteState(d *schema.ResourceData, controlID, resourceID, typeURI, controlState string, mute map[string]interface{}) {
	d.Set("control_id", controlID)
	d.Set("state", controlState)
	if d.Get("resource").(string) == "" {
		d.Set("resource", resourceID)
	}
	if d.Get("control_type").(string) == "" {
		d.Set("control_type", typeURI)
	}

	// What the mute leaves out is not set: an empty value is what a plan without it expects.
	note, _ := mute["note"].(string)
	d.Set("note", note)
	toTimestamp, _ := mute["toTimestamp"].(string)
	d.Set("to_timestamp", toTimestamp)
	states, _ := mute["untilStates"].([]interface{})
	d.Set("until_states", states)
}

// controlMuteOf is the mute in an answer. An answer with no mute in it is an error: the control was not muted.
func controlMuteOf(answer *apiClient.MuteControl) (map[string]interface{}, error) {
	mute, ok := answer.Mute.(map[string]interface{})
	if !ok || answer.Turbot["id"] == "" {
		return nil, fmt.Errorf("the answer to the mute has no mute in it, so the control may not be muted")
	}
	return mute, nil
}

// Mute a control
func resourceTurbotControlMuteCreate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	input, err := controlMuteCreateInput(d)
	if err != nil {
		return err
	}
	answer, err := client.MuteControl(input)
	if err != nil {
		return err
	}
	mute, err := controlMuteOf(answer)
	if err != nil {
		return err
	}

	d.SetId(answer.Turbot["id"])
	setControlMuteState(d, answer.Turbot["id"], answer.Turbot["resourceId"], answer.Type.Uri, answer.State, mute)
	return nil
}

// Read control mute configuration
func resourceTurbotControlMuteRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	control, err := client.ReadControl(apiClient.ControlIdArgument(controlMuteID(d)))
	if err != nil {
		if errors.NotFoundError(err) {
			// control was not found - clear id, so the next plan mutes it again
			d.SetId("")
			return nil
		}
		return err
	}
	// A control that is no longer muted (someone unmuted it outside Terraform) has no mute: the mute is gone.
	mute, muted := control.Mute.(map[string]interface{})
	if !muted {
		d.SetId("")
		return nil
	}

	d.SetId(control.Turbot["id"])
	setControlMuteState(d, control.Turbot["id"], control.Turbot["resourceId"], control.Type.Uri, control.State, mute)
	return nil
}

// Update control mute configuration
func resourceTurbotControlMuteUpdate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	answer, err := client.MuteControl(controlMuteUpdateInput(d))
	if err != nil {
		return err
	}
	mute, err := controlMuteOf(answer)
	if err != nil {
		return err
	}

	setControlMuteState(d, answer.Turbot["id"], answer.Turbot["resourceId"], answer.Type.Uri, answer.State, mute)
	return nil
}

// Unmute a control
func resourceTurbotControlMuteDelete(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	_, err := client.UnMuteControl(map[string]interface{}{"id": controlMuteID(d)})
	return err
}

func resourceTurbotControlMuteImport(d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	if err := resourceTurbotControlMuteRead(d, meta); err != nil {
		return nil, err
	}
	return []*schema.ResourceData{d}, nil
}

// resourceTurbotControlMuteCustomizeDiff decides what a change to the
// control, the resource or the control type means. Each of the three replaces the mute (the old control is unmuted),
// except a change of spelling: the state holds what the person wrote or what Guardrails answered, an aka or an id, and
// the other spelling of the same thing is no change.
func resourceTurbotControlMuteCustomizeDiff(d *schema.ResourceDiff, meta interface{}) error {
	if d.Id() == "" {
		// A new mute has no earlier control to compare with. Whether it names its control is checked when it is made:
		// a plan cannot tell an argument that is left out from one that is not known yet.
		return nil
	}

	client, _ := meta.(*apiClient.Client)
	var control *apiClient.Control
	for _, key := range []string{"control_id", "resource", "control_type"} {
		if !d.HasChange(key) {
			continue
		}
		same := false
		if client != nil && d.NewValueKnown(key) {
			if control == nil && key != "control_id" {
				oldID, _ := d.GetChange("control_id")
				read, err := client.ReadControl(apiClient.ControlIdArgument(oldID.(string)))
				if err != nil && !errors.NotFoundError(err) {
					return err
				}
				control = read
			}
			_, newValue := d.GetChange(key)
			var err error
			same, err = controlMuteSpellingOfSame(client, key, newValue.(string), d, control)
			if err != nil {
				return err
			}
		}
		if same {
			if err := d.Clear(key); err != nil {
				return err
			}
		} else if err := d.ForceNew(key); err != nil {
			return err
		}
	}
	return nil
}

// controlMuteSpellingOfSame is whether the new value of an argument names what the mute has now. An object Guardrails
// does not find is not the same.
func controlMuteSpellingOfSame(client *apiClient.Client, key, value string, d *schema.ResourceDiff, control *apiClient.Control) (bool, error) {
	var current string
	var found string
	var err error
	switch key {
	case "control_id":
		old, _ := d.GetChange("control_id")
		current = old.(string)
		var read *apiClient.Control
		if read, err = client.ReadControl(apiClient.ControlIdArgument(value)); err == nil {
			found = read.Turbot["id"]
		}
	case "resource":
		if control == nil {
			return false, nil
		}
		current = control.Turbot["resourceId"]
		found, err = controlMuteResourceID(client, value)
	case "control_type":
		if control == nil {
			return false, nil
		}
		if value == control.Type.Uri {
			return true, nil
		}
		if current, err = controlMuteResourceID(client, control.Type.Uri); err == nil {
			found, err = controlMuteResourceID(client, value)
		}
	}
	if err != nil {
		if errors.NotFoundError(err) {
			return false, nil
		}
		return false, err
	}
	return current != "" && found == current, nil
}

// controlMuteResourceID is the id of the resource, or of the control type, an id or an aka names.
func controlMuteResourceID(client *apiClient.Client, idOrAka string) (string, error) {
	resource, err := client.ReadResource(idOrAka, nil)
	if err != nil {
		return "", err
	}
	return resource.Turbot.Id, nil
}
