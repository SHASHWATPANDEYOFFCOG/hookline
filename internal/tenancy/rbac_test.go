package tenancy

import "testing"

// TestRBACMatrix checks every role against every minimum role used by the API.
func TestRBACMatrix(t *testing.T) {
	roles := []Role{RoleViewer, RoleDeveloper, RoleAdmin, RoleOwner}
	// want[i][j]: does roles[i] satisfy minimum roles[j]?
	want := [4][4]bool{
		{true, false, false, false},
		{true, true, false, false},
		{true, true, true, false},
		{true, true, true, true},
	}
	for i, r := range roles {
		for j, min := range roles {
			p := Principal{Kind: KindUser, Role: r}
			if got := p.Allows(Permission{MinRole: min}); got != want[i][j] {
				t.Errorf("%s vs min %s: got %v want %v", r, min, got, want[i][j])
			}
		}
	}
}

func TestUnknownRoleDenied(t *testing.T) {
	p := Principal{Kind: KindUser, Role: "superuser"}
	if p.Allows(Permission{MinRole: RoleViewer}) {
		t.Fatal("unknown role must be denied")
	}
	if (Principal{Kind: KindUser, Role: RoleOwner}).Allows(Permission{Scope: "messages:write"}) {
		t.Fatal("route with no MinRole must deny users")
	}
}

func TestAPIKeyScopes(t *testing.T) {
	k := Principal{Kind: KindAPIKey, Scopes: []string{"messages:write"}}
	cases := []struct {
		perm Permission
		want bool
	}{
		{Permission{MinRole: RoleViewer, Scope: "messages:write"}, true},
		{Permission{MinRole: RoleViewer, Scope: "messages:read"}, false},
		{Permission{MinRole: RoleViewer}, false}, // dashboard-only route
		{Permission{MinRole: RoleOwner}, false},
	}
	for _, c := range cases {
		if got := k.Allows(c.perm); got != c.want {
			t.Errorf("%+v: got %v want %v", c.perm, got, c.want)
		}
	}
	if (Principal{}).Allows(Permission{MinRole: RoleViewer, Scope: "x"}) {
		t.Fatal("zero principal must be denied")
	}
}
