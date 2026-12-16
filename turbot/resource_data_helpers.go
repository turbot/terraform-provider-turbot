package turbot

import (
	"log"
	"sync"
	"time"

	"github.com/hashicorp/terraform/helper/resource"
	"github.com/hashicorp/terraform/helper/schema"
	"github.com/iancoleman/strcase"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"github.com/turbot/terraform-provider-turbot/helpers"
)

// given the resource data and a list of properties, construct a map of property values
func mapFromResourceData(d *schema.ResourceData, properties []interface{}) map[string]interface{} {
	// each element in the 'properties' array is either a map defining explicit name mappings, or a string containing the terraform property name.
	// this is converted to the turbot property name by performing a snake case -> lowerCamelCase conversion
	// to build the output map:
	// 1) extract the value from ResourceData using the terraform property name
	// 2) add the property to a map using the turbot property name
	var propertyMap = map[string]interface{}{}
	for _, element := range properties {
		terraformToTurbotMap, ok := element.(map[string]string)
		// if terraformProperty is a map, perform explicit mapping and merge result with existing map
		if ok {
			helpers.MergeMaps(propertyMap, mapFromResourceDataWithPropertyMap(d, terraformToTurbotMap))
		} else {
			// otherwise perform automatic mapping from snake case (Terraform format) to lowerCamelCase (Turbot format).
			terraformProperty := element.(string)
			value, propertySet := d.GetOk(terraformProperty)
			// if property is set, map it
			if propertySet {
				var turbotProperty = strcase.ToLowerCamel(terraformProperty)
				propertyMap[turbotProperty] = value
			}
		}
	}
	return propertyMap
}

// given the resource data and a map of properties (terraform property name -> output property name), construct a map of property values
func mapFromResourceDataWithPropertyMap(d *schema.ResourceData, terraformToTurbotMap map[string]string) map[string]interface{} {
	var resourcePropertyMap = map[string]interface{}{}
	for terraform, turbot := range terraformToTurbotMap {
		// get schema for property
		value, propertySet := d.GetOk(terraform)
		if propertySet {
			resourcePropertyMap[turbot] = value
		}
	}
	return resourcePropertyMap
}

// given a resource aka, fetch all akas for the resource and store in resourceData using 'propertyName'
func storeAkas(aka, propertyName string, d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)
	akas, err := client.GetResourceAkas(aka)
	if err != nil {
		return err
	}
	// assign akas
	d.Set(propertyName, akas)
	return nil
}

// storeAkasOfNewObject is storeAkas for a create, run after the new object's id is in the ResourceData. The akas only
// feed the diff of the argument that names a parent, and the next refresh reads them again, so a failure to read them
// must not fail the create: the error would leave Terraform with an object it made and never recorded, or a tainted one
// it would replace. It logs a warning and goes on.
func storeAkasOfNewObject(aka, propertyName string, d *schema.ResourceData, meta interface{}) {
	if err := storeAkas(aka, propertyName, d, meta); err != nil {
		log.Printf("[WARN] object %s was created, but its %s could not be read, so they stay empty until the next refresh: %s", d.Id(), propertyName, err)
	}
}

// readNewObject is the read a create runs to fill in what the create did not return. The id is in the ResourceData
// already, and a failure of the read keeps it there: the object exists in Guardrails, the next refresh reads it again,
// and an error would have Terraform taint the object and replace it. Read clears the id when it finds nothing, so the
// id goes back.
func readNewObject(d *schema.ResourceData, meta interface{}, read func(*schema.ResourceData, interface{}) error) error {
	id := d.Id()
	if err := read(d, meta); err != nil {
		log.Printf("[WARN] object %s was created, but reading it back failed, so its state is filled in by the next refresh: %s", id, err)
		d.SetId(id)
	}
	return nil
}

// retryPollInterval is how long retryUntil waits between two attempts. Zero keeps the Terraform SDK's own backoff
// (500ms, growing to 10s), which is what a run against a workspace uses. The unit tests set it to a millisecond so a
// retry costs no real time.
var retryPollInterval time.Duration

// retryUntil is resource.Retry with a poll interval a test can shorten. With retryPollInterval at zero it waits exactly
// as resource.Retry does.
func retryUntil(timeout time.Duration, f resource.RetryFunc) error {
	// Refresh runs on another goroutine, so the error it leaves is guarded.
	var lastErr error
	var lastErrMu sync.Mutex
	conf := &resource.StateChangeConf{
		Pending:      []string{"retryableerror"},
		Target:       []string{"success"},
		Timeout:      timeout,
		MinTimeout:   500 * time.Millisecond,
		PollInterval: retryPollInterval,
		Refresh: func() (interface{}, string, error) {
			retryErr := f()
			lastErrMu.Lock()
			defer lastErrMu.Unlock()
			if retryErr == nil {
				lastErr = nil
				return 42, "success", nil
			}
			lastErr = retryErr.Err
			if retryErr.Retryable {
				return 42, "retryableerror", nil
			}
			return nil, "quit", retryErr.Err
		},
	}
	_, waitErr := conf.WaitForState()
	lastErrMu.Lock()
	defer lastErrMu.Unlock()
	// The last error the attempt itself gave is more useful than "timeout while waiting".
	if lastErr == nil {
		return waitErr
	}
	return lastErr
}
