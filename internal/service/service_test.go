package service

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/NONERUN/zapman/internal/engine"
	"github.com/NONERUN/zapman/internal/spec"
)

// The tests use only fakeHost. They do not touch the services of this
// computer and do not need administrator rights.

type fakeService struct {
	status ServiceStatus
	rec    Record
	cfg    Config
	// gone is the number of Query calls after Delete until the service is
	// gone. -1: the service is not deleted.
	gone int
}

type fakeHost struct {
	elevated bool
	services map[string]*fakeService
	log      []string
	// createFails is the number of Create calls that fail.
	createFails int
	// startCodes are the exit codes of the next starts. 0: the service runs.
	startCodes []uint32
	// stopAfterRunning: a new service (with a hash) stops with this code
	// at the first Query after Running.
	stopAfterRunning uint32
	engines          int
	// tcp is the value of the timestamps line of netsh: enabled or disabled.
	tcp      string
	tcpFails bool
	// badReadBack: ReadRecord gives an other ImagePath for this ImagePath.
	badReadBack string
	// goneOnStop: Stop of this service deletes it, as the WinDivert driver
	// does when it unloads.
	goneOnStop string
	// killFails: KillEngines gives an error.
	killFails bool
	// deleteFails: Delete gives an error and does not delete.
	deleteFails bool
	// startErr: Start gives this error. With startErrCode != 0 the process
	// stopped with this code; else the status does not change.
	startErr     error
	startErrCode uint32
	// startPending: Start leaves the service in StartPending.
	startPending bool
}

func newFake() *fakeHost {
	return &fakeHost{elevated: true, services: map[string]*fakeService{}, tcp: "enabled"}
}

func (h *fakeHost) add(name string, st State, r Record) *fakeService {
	s := &fakeService{status: ServiceStatus{State: st}, rec: r, cfg: DefaultConfig(), gone: -1}
	h.services[name] = s
	return s
}

func (h *fakeHost) get(name string) (*fakeService, error) {
	s := h.services[name]
	if s == nil {
		return nil, fmt.Errorf("%s: %w", name, ErrNotInstalled)
	}
	return s, nil
}

func (h *fakeHost) Elevated() bool { return h.elevated }

func (h *fakeHost) Query(name string) (ServiceStatus, error) {
	s, err := h.get(name)
	if err != nil {
		return ServiceStatus{}, err
	}
	if s.gone >= 0 {
		if s.gone == 0 {
			delete(h.services, name)
			return ServiceStatus{}, fmt.Errorf("%s: %w", name, ErrNotInstalled)
		}
		s.gone--
	}
	if s.status.State == Running && h.stopAfterRunning != 0 && s.rec.Hash != "" {
		s.status = ServiceStatus{State: Stopped, ExitCode: h.stopAfterRunning}
		h.stopAfterRunning = 0
	}
	return s.status, nil
}

func (h *fakeHost) ReadConfig(name string) (Config, error) {
	s, err := h.get(name)
	if err != nil {
		return Config{}, err
	}
	return s.cfg, nil
}

func (h *fakeHost) Create(name, imagePath string, c *Config) error {
	h.log = append(h.log, "create "+name)
	if h.createFails > 0 {
		h.createFails--
		return errors.New("ERROR_SERVICE_MARKED_FOR_DELETE")
	}
	if _, ok := h.services[name]; ok {
		return errors.New("ERROR_SERVICE_EXISTS")
	}
	if c.DisplayName == "" || c.StartType == 0 {
		return fmt.Errorf("bad config %+v", *c)
	}
	h.add(name, Stopped, Record{ImagePath: imagePath}).cfg = *c
	return nil
}

func (h *fakeHost) Delete(name string) error {
	h.log = append(h.log, "delete "+name)
	s, err := h.get(name)
	if err != nil {
		return err
	}
	if h.deleteFails {
		return errors.New("access denied")
	}
	if s.gone < 0 {
		s.gone = 2
	}
	return nil
}

func (h *fakeHost) Start(name string) error {
	h.log = append(h.log, "start "+name)
	s, err := h.get(name)
	if err != nil {
		return err
	}
	if s.gone >= 0 {
		return errors.New("ERROR_SERVICE_MARKED_FOR_DELETE")
	}
	if h.startErr != nil {
		if h.startErrCode != 0 {
			s.status = ServiceStatus{State: Stopped, ExitCode: h.startErrCode}
		}
		return h.startErr
	}
	code := uint32(0)
	if len(h.startCodes) > 0 {
		code, h.startCodes = h.startCodes[0], h.startCodes[1:]
	}
	if code != 0 {
		s.status = ServiceStatus{State: Stopped, ExitCode: code}
		return nil
	}
	if h.startPending {
		s.status.State = StartPending
		return nil
	}
	s.status = ServiceStatus{State: Running}
	return nil
}

func (h *fakeHost) Stop(name string) error {
	h.log = append(h.log, "stop "+name)
	s, err := h.get(name)
	if err != nil {
		return err
	}
	if s.status.State == StartPending {
		return errors.New("ERROR_SERVICE_CANNOT_ACCEPT_CTRL")
	}
	s.status.State = Stopped
	if name == h.goneOnStop {
		delete(h.services, name)
	}
	return nil
}

func (h *fakeHost) ReadRecord(name string) (Record, error) {
	s, err := h.get(name)
	if err != nil {
		return Record{}, err
	}
	r := s.rec
	r.Games = slices.Clone(r.Games)
	if h.badReadBack != "" && r.ImagePath == h.badReadBack {
		r.ImagePath += " --edited"
	}
	return r, nil
}

func (h *fakeHost) WriteRecord(name string, r *Record) error {
	h.log = append(h.log, "write "+name)
	s, err := h.get(name)
	if err != nil {
		return err
	}
	s.rec.Strategy, s.rec.Version, s.rec.Hash, s.rec.Legacy = r.Strategy, r.Version, r.Hash, r.Legacy
	s.rec.Games = slices.Clone(r.Games)
	return nil
}

func (h *fakeHost) TCPShowGlobal() ([]byte, error) {
	return []byte("TCP Global Parameters\r\n------\r\nECN Capability : disabled\r\nRFC 1323 Timestamps : " + h.tcp + " \r\n"), nil
}

func (h *fakeHost) TCPEnableTimestamps() error {
	h.log = append(h.log, "tcp on")
	if h.tcpFails {
		return errors.New("access denied")
	}
	h.tcp = "enabled"
	return nil
}

func (h *fakeHost) KillEngines() (int, error) {
	h.log = append(h.log, "kill")
	if h.killFails {
		return 0, errors.New("access denied")
	}
	// The SCM stops a service when its process stops.
	if s := h.services[Name]; s != nil && s.status.State == StartPending {
		s.status.State = Stopped
	}
	n := h.engines
	h.engines = 0
	return n, nil
}

// fakeClock is a clock that goes forward only in Sleep.
type fakeClock struct{ t time.Time }

func (c *fakeClock) sleep(d time.Duration) { c.t = c.t.Add(d) }
func (c *fakeClock) now() time.Time        { return c.t }

func newManager(h *fakeHost) *Manager {
	c := &fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	return &Manager{Host: h, Sleep: c.sleep, Now: c.now}
}

const exe = `"C:\Program Files\zapman\bin\winws.exe"`

func testPlan() Plan {
	return Plan{
		Strategy:  "flowseal-z1/general (ALT11)",
		Version:   "Flowseal 1.10.4 r3",
		Games:     []string{"sky 2"},
		ImagePath: exe + ` --wf-tcp=80,443 --filter-tcp=443 --dpi-desync=fake`,
	}
}

func oldRecord() Record {
	return Record{ImagePath: exe + ` --wf-tcp=443 --old`, Strategy: "general"}
}

func TestInstallNew(t *testing.T) {
	h := newFake()
	m := newManager(h)
	p := testPlan()
	if err := m.Install(p); err != nil {
		t.Fatal(err)
	}
	s := h.services[Name]
	if s == nil || s.status.State != Running {
		t.Fatalf("service: %+v", s)
	}
	want := Record{ImagePath: p.ImagePath, Strategy: p.Strategy, Version: p.Version, Games: p.Games, Hash: p.Hash()}
	if !reflect.DeepEqual(s.rec, want) {
		t.Fatalf("record:\n got %+v\nwant %+v", s.rec, want)
	}
	if !reflect.DeepEqual(s.cfg, DefaultConfig()) {
		t.Errorf("config: %+v", s.cfg)
	}
	if want := []string{"kill", "create zapret", "write zapret", "start zapret"}; !reflect.DeepEqual(h.log, want) {
		t.Errorf("log: %v", h.log)
	}
	st, err := m.Status(&p)
	if err != nil || !st.Installed || st.State != Running || st.Outdated || st.Engine != spec.Winws || st.Edited {
		t.Fatalf("status %+v, %v", st, err)
	}
}

func TestInstallReplaces(t *testing.T) {
	h := newFake()
	old := h.add(Name, Running, oldRecord())
	old.rec.Legacy = "old name"
	h.engines = 1
	m := newManager(h)
	if err := m.Install(testPlan()); err != nil {
		t.Fatal(err)
	}
	want := []string{"stop zapret", "kill", "delete zapret", "create zapret", "write zapret", "start zapret"}
	if !reflect.DeepEqual(h.log, want) {
		t.Errorf("log: %v", h.log)
	}
	s := h.services[Name]
	if s == old || s.rec.Strategy != testPlan().Strategy || s.rec.Legacy != "" {
		t.Errorf("service: %+v", s)
	}
}

// TestInstallKeepsOld checks that the old service runs again when the stop
// or the delete before the new service fails.
func TestInstallKeepsOld(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(h *fakeHost)
	}{
		{"kill fails", func(h *fakeHost) { h.killFails = true }},
		{"delete fails", func(h *fakeHost) { h.deleteFails = true }},
		{"kill fails, service gone", func(h *fakeHost) { h.killFails, h.goneOnStop = true, Name }},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newFake()
			h.add(Name, Running, oldRecord())
			c.set(h)
			m := newManager(h)
			if err := m.Install(testPlan()); err == nil || !strings.Contains(err.Error(), "access denied") {
				t.Fatalf("got %v", err)
			}
			s := h.services[Name]
			if s == nil || s.status.State != Running || s.rec.ImagePath != oldRecord().ImagePath {
				t.Fatalf("service: %+v, log %v", s, h.log)
			}
		})
	}
}

func TestInstallCreateRetry(t *testing.T) {
	h := newFake()
	h.createFails = 3
	m := newManager(h)
	if err := m.Install(testPlan()); err != nil {
		t.Fatal(err)
	}
	h2 := newFake()
	h2.createFails = createTries
	m2 := newManager(h2)
	if err := m2.Install(testPlan()); err == nil || !strings.Contains(err.Error(), "make the zapret service") {
		t.Fatalf("got %v", err)
	}
}

func TestInstallRestore(t *testing.T) {
	for name, set := range map[string]func(h *fakeHost){
		"start":     func(h *fakeHost) { h.startCodes = []uint32{1} },
		"settle":    func(h *fakeHost) { h.stopAfterRunning = 5 },
		"read-back": func(h *fakeHost) { h.badReadBack = testPlan().ImagePath },
	} {
		// The old service gets the state that it had before Install.
		for _, before := range []State{Running, Stopped} {
			t.Run(name+" "+before.String(), func(t *testing.T) {
				h := newFake()
				h.add(Name, before, oldRecord())
				set(h)
				m := newManager(h)
				err := m.Install(testPlan())
				if err == nil || strings.Contains(err.Error(), "restore") {
					t.Fatalf("got %v", err)
				}
				s := h.services[Name]
				if s == nil || s.rec.ImagePath != oldRecord().ImagePath || s.rec.Strategy != "general" {
					t.Fatalf("the old service is not back: %+v (%v)", s, err)
				}
				if s.status.State != before {
					t.Errorf("the old service is %v, not %v", s.status.State, before)
				}
			})
		}
	}
}

func TestInstallRestoreStartFails(t *testing.T) {
	h := newFake()
	h.add(Name, Running, oldRecord())
	h.startCodes = []uint32{1, 2}
	m := newManager(h)
	err := m.Install(testPlan())
	if err == nil || !strings.Contains(err.Error(), "0x00000001") || !strings.Contains(err.Error(), "start the old service") {
		t.Fatalf("got %v", err)
	}
	if s := h.services[Name]; s == nil || s.rec.Strategy != "general" {
		t.Fatalf("the old service is not back: %+v", s)
	}
}

func TestInstallRestoreNone(t *testing.T) {
	h := newFake()
	h.startCodes = []uint32{1}
	m := newManager(h)
	if err := m.Install(testPlan()); err == nil || !strings.Contains(err.Error(), "0x00000001") {
		t.Fatalf("got %v", err)
	}
	if _, ok := h.services[Name]; ok {
		t.Fatal("the failed service is still there")
	}
}

// foreignConfig is the configuration of a service of an other program.
func foreignConfig() Config {
	return Config{
		DisplayName: "zapret DPI", Description: "made by service.bat", StartType: StartDemand, DelayedAutoStart: true,
		ErrorControl: ErrorNormal, Dependencies: []string{"WinDivert", "+NetworkProvider"}, StartName: `NT AUTHORITY\LocalService`,
		Recovery: Recovery{Actions: []RecoveryAction{{Type: 1, Delay: 60000}}, ResetPeriod: 86400, NonCrash: true},
	}
}

func TestInstallRestoreConfig(t *testing.T) {
	h := newFake()
	old := h.add(Name, Stopped, Record{ImagePath: exe + " --foreign", Legacy: "general.bat"})
	old.cfg = foreignConfig()
	h.startCodes = []uint32{1}
	m := newManager(h)
	if err := m.Install(testPlan()); err == nil {
		t.Fatal("no error")
	}
	s := h.services[Name]
	if s == nil || !reflect.DeepEqual(s.cfg, foreignConfig()) || s.rec.Legacy != "general.bat" || s.rec.ImagePath != exe+" --foreign" {
		t.Fatalf("the old service is not back exactly: %+v", s)
	}
}

func TestSnapshotRestore(t *testing.T) {
	for _, before := range []State{Running, Stopped} {
		t.Run(before.String(), func(t *testing.T) {
			h := newFake()
			rec := Record{ImagePath: exe + " --foreign", Strategy: "x", Version: "3", Games: []string{"g@1"}, Hash: "h", Legacy: "old"}
			h.add(Name, before, rec).cfg = foreignConfig()
			m := newManager(h)
			snap, err := m.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			want := Snapshot{Installed: true, Config: foreignConfig(), Record: rec, Running: before == Running}
			if !reflect.DeepEqual(snap, want) {
				t.Fatalf("snapshot:\n got %+v\nwant %+v", snap, want)
			}
			if err := m.Remove(); err != nil {
				t.Fatal(err)
			}
			if err := m.Restore(&snap); err != nil {
				t.Fatal(err)
			}
			s := h.services[Name]
			if s == nil || !reflect.DeepEqual(s.cfg, foreignConfig()) || !reflect.DeepEqual(s.rec, rec) || s.status.State != before {
				t.Fatalf("service: %+v", s)
			}
		})
	}
}

func TestRestoreNone(t *testing.T) {
	h := newFake()
	h.elevated = false
	m := newManager(h)
	snap, err := m.Snapshot()
	if err != nil || snap.Installed {
		t.Fatalf("snapshot %+v, %v", snap, err)
	}
	if err := m.Restore(&snap); err != nil || len(h.log) != 0 {
		t.Fatalf("restore: %v, log %v", err, h.log)
	}
	h.add(Name, Stopped, oldRecord()).cfg = DefaultConfig()
	if snap, _ = m.Snapshot(); !snap.Installed {
		t.Fatal("no service in the snapshot")
	}
	if err := m.Restore(&snap); !errors.Is(err, ErrNotElevated) {
		t.Fatalf("got %v", err)
	}
}

func TestInstallDLLRetry(t *testing.T) {
	h := newFake()
	h.startCodes = []uint32{engine.StatusDLLInitFailed}
	m := newManager(h)
	if err := m.Install(testPlan()); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(strings.Join(h.log, ","), "start zapret"); n != 2 {
		t.Errorf("%d starts: %v", n, h.log)
	}

	h = newFake()
	h.startCodes = []uint32{engine.StatusDLLInitFailed, engine.StatusDLLInitFailed, 0}
	m = newManager(h)
	err := m.Install(testPlan())
	if err == nil || !strings.Contains(err.Error(), "STATUS_DLL_INIT_FAILED") || !strings.Contains(err.Error(), "antivirus") {
		t.Fatalf("got %v", err)
	}
}

func TestInstallChecks(t *testing.T) {
	long := testPlan()
	long.ImagePath = exe + " " + strings.Repeat("a", engine.MaxCommandLine)
	noQuote := testPlan()
	noQuote.ImagePath = `C:\Program Files\zapman\bin\winws.exe --x`
	noName := testPlan()
	noName.Strategy = ""
	for name, p := range map[string]Plan{"long": long, "quote": noQuote, "strategy": noName} {
		h := newFake()
		m := newManager(h)
		if err := m.Install(p); err == nil {
			t.Errorf("%s: no error", name)
		}
		if len(h.log) != 0 {
			t.Errorf("%s: calls %v", name, h.log)
		}
	}
}

func TestNotElevated(t *testing.T) {
	h := newFake()
	h.elevated = false
	h.add(Name, Running, oldRecord())
	m := newManager(h)
	for name, f := range map[string]func() error{
		"install": func() error { return m.Install(testPlan()) },
		"remove":  m.Remove,
		"start":   m.Start,
		"stop":    m.Stop,
	} {
		if err := f(); !errors.Is(err, ErrNotElevated) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if len(h.log) != 0 {
		t.Errorf("calls: %v", h.log)
	}
	// Status does not need administrator rights.
	if st, err := m.Status(nil); err != nil || !st.Installed {
		t.Errorf("status: %+v, %v", st, err)
	}
}

func TestRemove(t *testing.T) {
	h := newFake()
	h.add(Name, Running, oldRecord())
	h.add("WinDivert", Running, Record{})
	h.engines = 2
	m := newManager(h)
	if err := m.Remove(); err != nil {
		t.Fatal(err)
	}
	want := []string{"stop zapret", "kill", "delete zapret", "stop WinDivert", "delete WinDivert", "delete WinDivert14"}
	if !reflect.DeepEqual(h.log, want) {
		t.Errorf("log: %v", h.log)
	}
	if len(h.services) != 0 {
		t.Errorf("services: %v", h.services)
	}
	// Nothing installed is not an error.
	if err := m.Remove(); err != nil {
		t.Fatal(err)
	}
}

func TestFreeBin(t *testing.T) {
	h := newFake()
	h.add(Name, Running, oldRecord())
	h.add("WinDivert", Running, Record{})
	h.engines = 1
	m := newManager(h)
	if err := m.FreeBin(); err != nil {
		t.Fatal(err)
	}
	want := []string{"stop zapret", "kill", "stop WinDivert"}
	if !reflect.DeepEqual(h.log, want) {
		t.Errorf("log: %v", h.log)
	}
	if len(h.services) != 2 {
		t.Errorf("FreeBin deleted a service: %v", h.services)
	}
	// Nothing installed is not an error.
	if err := newManager(newFake()).FreeBin(); err != nil {
		t.Fatal(err)
	}
}

// The WinDivert driver deletes its service when it unloads. Seen on a real
// computer: Remove gave "WinDivert: ... not installed".
func TestRemoveDriverGoneOnStop(t *testing.T) {
	h := newFake()
	h.add(Name, Running, oldRecord())
	h.add("WinDivert", Running, Record{})
	h.goneOnStop = "WinDivert"
	m := newManager(h)
	if err := m.Remove(); err != nil {
		t.Fatal(err)
	}
	if len(h.services) != 0 {
		t.Errorf("services: %v", h.services)
	}
}

func TestDeleteTimeout(t *testing.T) {
	h := newFake()
	h.add(Name, Stopped, oldRecord()).gone = 1 << 30
	m := newManager(h)
	if err := m.Remove(); !errors.Is(err, ErrDeletePending) || !strings.Contains(err.Error(), "still there") {
		t.Fatalf("got %v", err)
	}
}

// TestInstallDeletePending: the delete of the old service waits too long (a
// handle keeps the service). The old service cannot start, but it goes
// later: Install waits for it again and makes it again.
func TestInstallDeletePending(t *testing.T) {
	h := newFake()
	h.add(Name, Running, oldRecord()).gone = 40
	m := newManager(h)
	err := m.Install(testPlan())
	if !errors.Is(err, ErrDeletePending) || strings.Contains(err.Error(), "restore") {
		t.Fatalf("got %v", err)
	}
	s := h.services[Name]
	if s == nil || s.gone >= 0 || s.status.State != Running || s.rec.ImagePath != oldRecord().ImagePath {
		t.Fatalf("the old service is not back: %+v, log %v", s, h.log)
	}
}

func TestStartStop(t *testing.T) {
	h := newFake()
	m := newManager(h)
	if err := m.Start(); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("start, not installed: %v", err)
	}
	if err := m.Stop(); err != nil {
		t.Fatalf("stop, not installed: %v", err)
	}
	h.add(Name, Running, oldRecord())
	if err := m.Start(); err != nil || len(h.log) != 0 {
		t.Fatalf("start, running: %v %v", err, h.log)
	}
	if err := m.Stop(); err != nil || h.services[Name].status.State != Stopped {
		t.Fatalf("stop: %v", err)
	}
	// An engine of an other program stops before the start.
	h.engines = 1
	h.log = nil
	if err := m.Start(); err != nil || h.services[Name].status.State != Running {
		t.Fatalf("start: %v", err)
	}
	if h.engines != 0 || len(h.log) == 0 || h.log[0] != "kill" {
		t.Errorf("engines %d, log %v", h.engines, h.log)
	}
	// Start does not change the service.
	if !reflect.DeepEqual(h.services[Name].rec, oldRecord()) {
		t.Errorf("record: %+v", h.services[Name].rec)
	}
}

func TestStartFailsExitCode(t *testing.T) {
	// The exit code 5 is from an earlier run: the error does not show it.
	h := newFake()
	h.add(Name, Stopped, oldRecord()).status.ExitCode = 5
	h.startErr = errors.New("ERROR_SERVICE_DISABLED")
	m := newManager(h)
	err := m.Start()
	if err == nil || strings.Contains(err.Error(), "0x00000005") || !strings.Contains(err.Error(), "ERROR_SERVICE_DISABLED") {
		t.Fatalf("stale code: %v", err)
	}
	// The process of this start stopped with a new code.
	h.startErrCode = 7
	err = m.Start()
	if err == nil || !strings.Contains(err.Error(), "0x00000007") {
		t.Fatalf("new code: %v", err)
	}
}

// TestStartTimeoutOldCode: the service stays in StartPending, and the exit
// code is STATUS_DLL_INIT_FAILED from an earlier run. Start gives the
// timeout and does not start the service a second time.
func TestStartTimeoutOldCode(t *testing.T) {
	h := newFake()
	h.add(Name, Stopped, oldRecord()).status.ExitCode = engine.StatusDLLInitFailed
	h.startPending = true
	m := newManager(h)
	err := m.Start()
	if err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("got %v", err)
	}
	if n := strings.Count(strings.Join(h.log, "\n"), "start "+Name); n != 1 {
		t.Errorf("%d starts, log %v", n, h.log)
	}
}

// TestStopStartPending: a service in StartPending does not accept the stop
// control. Stop stops the engine process, and then the service is stopped.
func TestStopStartPending(t *testing.T) {
	h := newFake()
	h.add(Name, StartPending, oldRecord())
	m := newManager(h)
	if err := m.Stop(); err != nil {
		t.Fatal(err)
	}
	if s := h.services[Name]; s.status.State != Stopped || !slices.Contains(h.log, "kill") {
		t.Errorf("state %v, log %v", s.status.State, h.log)
	}
}

func TestStatus(t *testing.T) {
	p := testPlan()
	cur := Record{ImagePath: p.ImagePath, Strategy: p.Strategy, Version: p.Version, Games: p.Games, Hash: p.Hash()}
	other := p.ImagePath + " --new"
	for _, c := range []struct {
		name   string
		edit   func(r *Record)
		reason Reason
		edited bool
	}{
		{"current", func(*Record) {}, ReasonNone, false},
		{"foreign", func(r *Record) { *r = Record{ImagePath: other} }, ReasonForeign, false},
		{"strategy", func(r *Record) { r.Strategy = "general" }, ReasonStrategy, false},
		{"version", func(r *Record) {
			r.Version = "Flowseal 1.10.4 r2"
			r.ImagePath, r.Hash = other, HashImagePath(other)
		}, ReasonVersion, false},
		{"game version", func(r *Record) {
			r.Games = []string{"sky 1"}
			r.ImagePath, r.Hash = other, HashImagePath(other)
		}, ReasonVersion, false},
		// The PowerShell version wrote only the strategy name.
		{"legacy", func(r *Record) { *r = Record{ImagePath: other, Strategy: p.Strategy} }, ReasonLegacy, false},
		{"legacy, same argv", func(r *Record) { *r = Record{ImagePath: p.ImagePath, Strategy: p.Strategy} }, ReasonNone, false},
		{"edited", func(r *Record) { r.ImagePath = other }, ReasonEdited, true},
		{"argv", func(r *Record) { r.ImagePath, r.Hash = other, HashImagePath(other) }, ReasonArgv, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newFake()
			r := cur
			c.edit(&r)
			h.add(Name, Stopped, r)
			m := newManager(h)
			st, err := m.Status(&p)
			if err != nil {
				t.Fatal(err)
			}
			if st.Reason != c.reason || st.Outdated != (c.reason != ReasonNone) || st.Edited != c.edited {
				t.Errorf("got reason %q outdated %v edited %v", st.Reason, st.Outdated, st.Edited)
			}
		})
	}
	m := newManager(newFake())
	if st, err := m.Status(&p); err != nil || st.Installed || st.Outdated {
		t.Errorf("not installed: %+v, %v", st, err)
	}
}

func TestEngineOf(t *testing.T) {
	for in, want := range map[string]spec.Engine{
		`"C:\z\bin\winws.exe" --x`:              spec.Winws,
		`"C:\z\bin\WINWS2.EXE" --chdir="C:\z"`:  spec.Winws2,
		`"C:\winws.exe dir\bin\winws2.exe" --x`: spec.Winws2,
		`C:\other.exe`:                          "",
	} {
		if got := EngineOf(in); got != want {
			t.Errorf("%s: got %q", in, got)
		}
	}
}

func TestExeOf(t *testing.T) {
	for in, want := range map[string]string{
		`"C:\Program Files\z\bin\winws.exe" --x`: `C:\Program Files\z\bin\winws.exe`,
		`C:\z\bin\winws.exe --x`:                 `C:\z\bin\winws.exe`,
		`"C:\z\bin\winws.exe"`:                   `C:\z\bin\winws.exe`,
		``:                                       ``,
	} {
		if got := ExeOf(in); got != want {
			t.Errorf("%s: got %q", in, got)
		}
	}
}

func TestPlanFor(t *testing.T) {
	cat, err := spec.LoadCatalog(filepath.Join("..", "..", "strategies"), "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := cat.Strategy("flowseal-z1/general (ALT11)")
	if err != nil {
		t.Fatal(err)
	}
	sky := cat.Game("sky")
	if sky == nil {
		t.Fatal("no stock strategy or game")
	}
	b := &engine.Build{Strategy: st, Games: []*spec.Game{sky}, Engine: spec.Winws, Exe: `C:\z\bin\winws.exe`, Bin: `C:\z\bin`, Lines: []string{"--wf-tcp=80"}}
	p := PlanFor(b)
	want := Plan{Strategy: st.Key(), Version: st.Version(), Games: b.GameVersions(), ImagePath: `"C:\z\bin\winws.exe" --wf-tcp=80`}
	if !reflect.DeepEqual(p, want) {
		t.Fatalf("got %+v", p)
	}
	if len(p.Hash()) != 64 || p.Hash() != HashImagePath(p.ImagePath) {
		t.Errorf("hash %q", p.Hash())
	}
}

func TestStateString(t *testing.T) {
	var st Status
	for _, tt := range []struct {
		s    State
		want string
	}{
		{st.State, "not installed"},
		{Running, "running"},
		{StopPending, "stop pending"},
		{State(9), "State(9)"},
	} {
		if got := tt.s.String(); got != tt.want {
			t.Errorf("State(%d).String() = %q, want %q", uint32(tt.s), got, tt.want)
		}
	}
}
