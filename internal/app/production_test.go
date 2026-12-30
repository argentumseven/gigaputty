package app

import (
	"github.com/argentumseven/gigaputty/internal/model"
	"os"
	"testing"
)

func TestProductionByAddress(t *testing.T) {
	a, _ := open(t)
	saved, err := a.SaveSession(model.Session{Host: "Core.test", Name: "core", Protocol: model.ProtoSSH, Production: true, Username: "owner", Criticality: 9}, Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	s := model.Session{Host: "core.TEST", Port: 22, Protocol: model.ProtoSSH}
	info, err := a.NewTab("", &s)
	if err != nil || !info.Guarded() || info.Session.Production || info.Session.Criticality != 0 || info.Session.Username != "" || info.Session.ID != "" {
		t.Fatalf("unexpected match: %+v, %v", info, err)
	}
	tab, _ := a.tab(info.ID)
	for _, want := range []bool{false, true} {
		saved.Production = want
		if _, err := a.SaveSession(saved, Passwords{}); err != nil {
			t.Fatal(err)
		}
		now := tab.info()
		if now.Guarded() != want || a.production(&now.Session) != want || now.Session.Production {
			t.Fatal("stale production guard", want, now)
		}
	}
	for _, mutate := range []func(*model.Session){
		func(x *model.Session) { x.Port = 2202 },
		func(x *model.Session) { x.Protocol = model.ProtoTelnet },
		func(x *model.Session) { x.Protocol = model.ProtoLocal },
		func(x *model.Session) { x.SSH.Jump = []string{"other"} },
		func(x *model.Session) { x.Proxy = model.ProxyOptions{Kind: "socks5", Host: "jump"} },
		func(x *model.Session) { x.Host = "lab.test" },
	} {
		other := s
		mutate(&other)
		i, err := a.NewTab("", &other)
		if err != nil || i.Guarded() {
			t.Errorf("%+v: %v %v", other, i.ProductionCheck, err)
		}
	}
	s.Port = 2202
	if !a.production(&s) {
		t.Fatal("the API must keep its broader host guard")
	}
	if productionCheck(s, nil, os.ErrPermission) == "" {
		t.Fatal("unreadable session list did not require confirmation")
	}
	if !sameHost("2001:db8::1", "2001:0db8:0:0:0:0:0:1") {
		t.Fatal("IPv6 spellings")
	}
}

func TestProductionGuardInvalidatesMacro(t *testing.T) {
	a, w := open(t)
	s := echoes(t)
	saved, err := a.SaveSession(s, Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	id := connect(t, a, w, s)
	tab, _ := a.tab(id)
	old := tab.info()
	saved.Production = true
	if _, err := a.SaveSession(saved, Passwords{}); err != nil {
		t.Fatal(err)
	}
	if !tab.info().Guarded() || a.RunMacroAt([]MacroTarget{{Tab: id, Generation: old.Generation, Guarded: old.Guarded()}}, "old", "echo", "") == nil {
		t.Fatal("stale target accepted")
	}
}
