package auth

import "testing"

func TestACLAllow(t *testing.T) {
	const (
		method = "/shopapi.inventory.v1.Inventory/Reserve"
		other  = "/shopapi.inventory.v1.Inventory/Release"
	)
	acl := ACL{
		method: {"orders": true},
	}

	cases := []struct {
		name   string
		method string
		caller string
		want   bool
	}{
		{"allowed caller", method, "orders", true},
		{"wrong caller", method, "attacker", false},
		{"unknown method denied", other, "orders", false},
		{"empty caller denied", method, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := acl.Allow(tc.method, tc.caller); got != tc.want {
				t.Fatalf("Allow(%q,%q) = %v, want %v", tc.method, tc.caller, got, tc.want)
			}
		})
	}

	t.Run("nil ACL allows all", func(t *testing.T) {
		var nilACL ACL
		if !nilACL.Allow(method, "anyone") {
			t.Fatal("nil ACL should allow")
		}
	})

	t.Run("empty ACL denies all", func(t *testing.T) {
		emptyACL := ACL{}
		if emptyACL.Allow(method, "orders") {
			t.Fatal("empty ACL should deny")
		}
	})
}
