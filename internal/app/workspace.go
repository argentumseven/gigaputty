package app

import (
	"encoding/json"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
)

// Decode only layout and address fields, on both sides of the persistence
// boundary. Older versions embedded arbitrary session configuration here.
type layoutNode struct {
	Kind     string       `json:"kind"`
	ID       string       `json:"id,omitempty"`
	Tabs     []string     `json:"tabs,omitempty"`
	Active   string       `json:"active,omitempty"`
	Dir      string       `json:"dir,omitempty"`
	Children []layoutNode `json:"children,omitempty"`
	Sizes    []float64    `json:"sizes,omitempty"`
}

func safeWorkspace(raw json.RawMessage) (json.RawMessage, error) {
	var state *struct {
		At     int `json:"at"`
		Spaces []struct {
			Name  string       `json:"name"`
			Root  *layoutNode  `json:"root"`
			Focus *string      `json:"focus"`
			Full  bool         `json:"full"`
			Wait  []layoutNode `json:"wait,omitempty"`  // tiles without a place
			Order []string     `json:"order,omitempty"` // of the tabs in the bar
		} `json:"spaces"`
		Tabs map[string]json.RawMessage `json:"tabs"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, err
	}
	if state == nil {
		return json.RawMessage("null"), nil
	}
	for key, v := range state.Tabs {
		var id string
		if json.Unmarshal(v, &id) == nil && id != "" {
			continue
		}
		var x model.Session
		if json.Unmarshal(v, &x) != nil || x.Protocol == "" || x.Protocol == model.ProtoLocal || x.Proxy.Kind != "" || len(x.SSH.Jump) > 0 {
			delete(state.Tabs, key)
			continue
		}
		state.Tabs[key], _ = json.Marshal(store.AddressOnly(x))
	}
	return json.Marshal(state)
}
