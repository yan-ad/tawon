package builtin_test

import (
	"testing"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/builtin"
	"github.com/tawon-app/tawon/engine/internal/manifest"
)

func TestRegisterAllCoversManifest(t *testing.T) {
	reg := driver.NewRegistry()
	builtin.RegisterAll(reg)
	for _, spec := range manifest.All() {
		d, err := reg.Get(spec.Kind)
		if err != nil {
			t.Errorf("%s: %v", spec.Kind, err)
			continue
		}
		if d.Kind() != spec.Kind {
			t.Errorf("driver for %s reports kind %s", spec.Kind, d.Kind())
		}
	}
}
