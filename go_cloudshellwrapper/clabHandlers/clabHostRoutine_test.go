package clabhandlers

import (
	"testing"

	"github.com/docker/docker/api/types/container"
)

// The link panel reads a container's MAC addresses by its name: r1 is not r10.
func TestContainerIDByNameIsExact(t *testing.T) {
	r1 := container.Summary{ID: "id-r1", Names: []string{"/clab-demo-r1"}}
	r10 := container.Summary{ID: "id-r10", Names: []string{"/clab-demo-r10"}}
	for _, containers := range [][]container.Summary{{r1, r10}, {r10, r1}} {
		for name, want := range map[string]string{"clab-demo-r1": "id-r1", "clab-demo-r10": "id-r10", "clab-demo-r": ""} {
			if got := containerIDByName(containers, name); got != want {
				t.Errorf("containerIDByName(%q) = %q, want %q", name, got, want)
			}
		}
	}
}
