package client

import (
	"errors"
	"fmt"
	"testing"

	"github.com/cohesity/go-sdk/v2/client/protection_group"
)

func TestIsNotFound(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{protection_group.NewGetProtectionGroupByIDDefault(404), true},
		{fmt.Errorf("wrapped: %w", protection_group.NewGetProtectionGroupByIDDefault(404)), true},
		{protection_group.NewGetProtectionGroupByIDDefault(500), false},
		{errors.New("connection refused"), false},
		{nil, false},
	} {
		if got := IsNotFound(tc.err); got != tc.want {
			t.Errorf("IsNotFound(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}
