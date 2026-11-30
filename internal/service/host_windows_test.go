package service

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"
)

// TestReadConfigSystem reads the configuration of system services with
// ReadConfig and with mgr.Service.Config, and compares them. It only reads:
// it opens the services for a query.
func TestReadConfigSystem(t *testing.T) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		t.Skipf("no service manager: %v", err)
	}
	defer windows.CloseServiceHandle(scm) //nolint:errcheck // a close of a read handle.
	checked := 0
	for _, name := range []string{"Dnscache", "EventLog", "Schedule", "W32Time"} {
		n, err := windows.UTF16PtrFromString(name)
		if err != nil {
			t.Fatal(err)
		}
		h, err := windows.OpenService(scm, n, windows.SERVICE_QUERY_CONFIG)
		if err != nil {
			continue
		}
		s := &mgr.Service{Name: name, Handle: h}
		want, err := s.Config()
		if err != nil {
			_ = s.Close()
			continue
		}
		// The long path keeps the display name of the key as it is, thus
		// an indirect name is not the same as the name of the SCM.
		long, err := readLongConfig(h, name)
		actions, aerr := s.RecoveryActions()
		_ = s.Close()
		if aerr != nil {
			t.Fatalf("RecoveryActions(%s): %v", name, aerr)
		}
		if err != nil {
			t.Fatalf("readLongConfig(%s): %v", name, err)
		}
		if long.DisplayName == "" || long.Description != want.Description ||
			long.StartType != want.StartType || long.DelayedAutoStart != want.DelayedAutoStart {
			t.Errorf("readLongConfig(%s) = %+v, mgr: %q %d %v", name, long,
				want.Description, want.StartType, want.DelayedAutoStart)
		}
		got, err := windowsHost{}.ReadConfig(name)
		if err != nil {
			t.Fatalf("ReadConfig(%s): %v", name, err)
		}
		if got.DisplayName != want.DisplayName || got.Description != want.Description ||
			got.StartType != want.StartType || got.DelayedAutoStart != want.DelayedAutoStart {
			t.Errorf("ReadConfig(%s) = %+v, mgr: %q %q %d %v", name, got,
				want.DisplayName, want.Description, want.StartType, want.DelayedAutoStart)
		}
		// The long path reads the account, the dependencies and the type
		// from the key: they must be the same as the values of the SCM.
		for _, c := range []Config{long, got} {
			if c.ServiceType != want.ServiceType || c.ErrorControl != want.ErrorControl ||
				c.LoadOrderGroup != want.LoadOrderGroup || !strings.EqualFold(c.StartName, want.ServiceStartName) ||
				!sameSet(c.Dependencies, want.Dependencies) {
				t.Errorf("%s: config %+v, mgr %+v", name, c, want)
			}
		}
		if len(got.Recovery.Actions) != len(actions) {
			t.Errorf("%s: recovery %+v, mgr %+v", name, got.Recovery, actions)
		}
		checked++
	}
	if checked == 0 {
		t.Skip("no system service to compare")
	}
}

// sameSet tells if a and b have the same strings in any order.
func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// TestReadConfigMissing checks that a service that is not there gives
// ErrNotInstalled.
func TestReadConfigMissing(t *testing.T) {
	_, err := windowsHost{}.ReadConfig("zapman-test-no-such-service")
	if !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("err = %v, want ErrNotInstalled", err)
	}
}

// TestReadConfigZapret reads the zapret service when this computer has it.
// Its ImagePath is frequently longer than the limit of QueryServiceConfig.
func TestReadConfigZapret(t *testing.T) {
	c, err := windowsHost{}.ReadConfig(Name)
	if errors.Is(err, ErrNotInstalled) {
		t.Skip("no zapret service")
	}
	if err != nil {
		t.Fatalf("ReadConfig(zapret): %v", err)
	}
	if c.DisplayName == "" {
		t.Fatalf("ReadConfig(zapret) = %+v", c)
	}
}

// TestEnablePrivilege enables a privilege in the token of the test process.
// An unknown name gives an error.
func TestEnablePrivilege(t *testing.T) {
	if err := enablePrivilege("SeShutdownPrivilege"); err != nil {
		t.Fatal(err)
	}
	if err := enablePrivilege("SeNoSuchPrivilege"); err == nil {
		t.Error("an unknown privilege: no error")
	}
}
