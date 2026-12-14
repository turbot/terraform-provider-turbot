package turbot

import "testing"

func TestPolicySettingPrecedenceValidation(t *testing.T) {
	v := resourceTurbotPolicySetting().Schema["precedence"].ValidateFunc
	if v == nil {
		t.Fatal("precedence must have a ValidateFunc")
	}
	for value, valid := range map[string]bool{
		"REQUIRED": true, "RECOMMENDED": true,
		"required": false, "recommended": false, "must": false, "should": false, "": false,
	} {
		_, errs := v(value, "precedence")
		if (len(errs) == 0) != valid {
			t.Errorf("precedence = %q: valid must be %t, errors %v", value, valid, errs)
		}
	}
}
