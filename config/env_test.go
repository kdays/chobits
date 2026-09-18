package config

import "testing"

func TestApplyEnvKeepsNilBoolPointer(t *testing.T) {
	type cfg struct {
		Flag *bool `yaml:"flag"`
	}
	var c cfg
	if err := ApplyEnv(&c, "TESTNILBOOL"); err != nil {
		t.Fatal(err)
	}
	if c.Flag != nil {
		t.Fatalf("unset *bool became %v", *c.Flag)
	}
}

func TestApplyEnvSetsBoolPointerFromEnv(t *testing.T) {
	t.Setenv("TESTSETBOOL_FLAG", "true")
	type cfg struct {
		Flag *bool `yaml:"flag"`
	}
	var c cfg
	if err := ApplyEnv(&c, "TESTSETBOOL"); err != nil {
		t.Fatal(err)
	}
	if c.Flag == nil || !*c.Flag {
		t.Fatalf("got %#v", c.Flag)
	}
}
