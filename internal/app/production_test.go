package app

import (
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
)

func TestProductionByAddress(t *testing.T) {
	a, _ := open(t)
	if _, err := a.SaveSession(model.Session{Name: "core", Protocol: model.ProtoSSH, Host: "Core.test", Production: true}, Passwords{}); err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]bool{"core.TEST": true, "lab.test": false} {
		i, err := a.NewTab("", &model.Session{Protocol: model.ProtoSSH, Host: host})
		if err != nil || i.Session.Production != want {
			t.Errorf("%s: %v, %v", host, i.Session.Production, err)
		}
	}
}
