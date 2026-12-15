package turbot

import (
	"testing"
	"time"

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

// The three of a mute's own properties, and what each is for. A mute builds its input from the package-level map
// controlProperties, and deletes from it as it goes (a create with a control id drops resource and control_type, an
// update drops the ids, a delete drops the rest), so one mute changes what the next one sends. A test puts the map back.
var pristineControlProperties = copyStringMap(controlProperties)

func copyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// restoreControlProperties gives a test the properties a first mute in a process sees, and puts them back after it.
func restoreControlProperties(t *testing.T) {
	t.Helper()
	reset := func() {
		for k := range controlProperties {
			delete(controlProperties, k)
		}
		for k, v := range pristineControlProperties {
			controlProperties[k] = v
		}
	}
	reset()
	t.Cleanup(reset)
}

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
