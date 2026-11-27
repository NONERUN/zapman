package main

import (
	"slices"
	"testing"

	"github.com/NONERUN/zapman/internal/spec"
)

func TestSelectOrigins(t *testing.T) {
	got, err := selectOrigins(options{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []spec.Origin{spec.OriginFlowsealZ1, spec.OriginFlowsealZ2}; !slices.Equal(got, want) {
		t.Errorf("all origins: got %v, want %v", got, want)
	}
	got, err = selectOrigins(options{Origin: "flowseal-z2", Ref: "2.0.0-rc"})
	if err != nil || !slices.Equal(got, []spec.Origin{spec.OriginFlowsealZ2}) {
		t.Errorf("flowseal-z2: got %v, %v", got, err)
	}
	if _, err := selectOrigins(options{Ref: "x"}); err == nil {
		t.Error("-ref without -origin: no error")
	}
	if _, err := selectOrigins(options{Origin: "zapman"}); err == nil {
		t.Error("zapman: no error")
	}
}

func TestSetTag(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{
			"add the fields",
			"{\n  \"$schema\": \"../schema/strategy.json\",\n  \"spec\": 2,\n  \"rules\": []\n}\n",
			"{\n  \"$schema\": \"../schema/strategy.json\",\n  \"spec\": 2,\n  \"upstream\": \"1.10.5\",\n  \"rev\": 1,\n  \"rules\": []\n}\n",
		},
		{
			"change the fields, CRLF",
			"{\r\n  \"spec\": 2,\r\n  \"upstream\": \"1.10.4\",\r\n  \"rev\": 3,\r\n  \"rules\": []\r\n}\r\n",
			"{\r\n  \"spec\": 2,\r\n  \"upstream\": \"1.10.5\",\r\n  \"rev\": 1,\r\n  \"rules\": []\r\n}\r\n",
		},
	}
	for _, c := range cases {
		got, err := setTag(c.in, "1.10.5")
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	if _, err := setTag("{\n  \"spec\": 2,\n  \"rev\": 2,\n  \"rules\": []\n}\n", "1.10.5"); err == nil {
		t.Error("rev without upstream: no error")
	}
}
