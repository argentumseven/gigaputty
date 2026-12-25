package importer

import (
	"os"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// The registry belongs to the user, so only a machine of GitHub is written to.
func TestRegistry(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") == "" {
		t.Skip("writes to the registry")
	}
	const putty = `Software\SimonTatham\PuTTY\Sessions\my%20box`
	key := func(path string, values map[string]any) {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
		if err != nil {
			t.Fatal(err)
		}
		defer k.Close()
		t.Cleanup(func() { registry.DeleteKey(registry.CURRENT_USER, path) })
		for name, v := range values {
			if s, ok := v.(string); ok {
				err = k.SetStringValue(name, s)
			} else {
				err = k.SetDWordValue(name, uint32(v.(int)))
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	key(putty, map[string]any{"HostName": "box", "Protocol": "ssh", "PortNumber": 2222, "UserName": "me"})
	r, err := PuTTY()
	if err != nil || len(r.Sessions) != 1 || r.Sessions[0].Name != "my box" || r.Sessions[0].Port != 2222 || r.Sessions[0].Username != "me" {
		t.Errorf("%v %+v", err, r)
	}
	dir := t.TempDir()
	key(`Software\GigaPuTTY test\A product`, map[string]any{"Config Path": dir})
	found := false
	for _, p := range configPaths() {
		found = found || p == dir
	}
	if !found {
		t.Errorf("%s is not in %q", dir, configPaths())
	}
}
