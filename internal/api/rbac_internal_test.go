package api

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

func TestEveryStaffRouteHasAPermission(t *testing.T) {
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`m\.Handle\("([A-Z]+) "\+p\+"(/admin/[^"]*)"`)
	for _, m := range re.FindAllStringSubmatch(string(src), -1) {
		if _, ok := routePerms[m[1]+" "+m[2]]; !ok {
			t.Errorf("%s %s has no permission in routePerms, so only owners can use it", m[1], m[2])
		}
	}
	for _, r := range staffRoles {
		for _, p := range r.perms {
			if !slices.Contains(allPerms, p) {
				t.Errorf("role %s has unknown permission %s", r.Key, p)
			}
		}
	}
}
