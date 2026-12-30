package main

import (
	"strings"
	"testing"
)

func TestValidateRejectsRemovedEnvVars(t *testing.T) {
	for _, tc := range removedEnvVars {
		t.Run(tc.oldName, func(t *testing.T) {
			t.Setenv(tc.oldName, "value")

			err := (&CommonConfig{}).Validate()
			if err == nil {
				t.Fatalf("Validate() error = nil, want error for %s", tc.oldName)
			}
			if !strings.Contains(err.Error(), tc.oldName) || !strings.Contains(err.Error(), tc.newName) {
				t.Fatalf("Validate() error = %q, want mention of %s and %s", err, tc.oldName, tc.newName)
			}
		})
	}
}
