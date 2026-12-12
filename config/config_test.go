package config

import (
	"fmt"
	"testing"
)

func TestPrivate(t *testing.T) {
	f, tr := false, true
	c := Config{Instances: []Instance{{Name: "dev", PrivateMode: &f}, {Name: "prod"}}}
	if !c.Private("prod") || c.Private("dev") {
		t.Fatal("default true, instance override false")
	}
	c.PrivateMode = &f
	if c.Private("prod") {
		t.Fatal("global false")
	}
	c.Instances[1].PrivateMode = &tr
	if !c.Private("prod") {
		t.Fatal("instance true beats global false")
	}
}

func TestTokensRejectInternalProfile(t *testing.T) {
	c := Config{}
	c.Auth.Tokens = []Token{{Name: "a", Token: "0123456789abcdef0123456789abcdef", Profiles: []string{"betrieb", InternalProfile}}}
	if c.CheckTokens() == nil {
		t.Fatal("konfig must not be assignable to tokens")
	}
}

func TestCheckInstances(t *testing.T) {
	for n, want := range map[int]bool{0: false, 1: true, 2: false} {
		c := Config{}
		for i := range n {
			c.Instances = append(c.Instances, Instance{Name: fmt.Sprint("i", i)})
		}
		if err := c.CheckInstances(); (err == nil) != want {
			t.Errorf("%d instances: err = %v", n, err)
		}
	}
}
