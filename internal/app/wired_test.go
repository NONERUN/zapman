package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/NONERUN/zapman/internal/config"
	"github.com/NONERUN/zapman/internal/engine"
	"github.com/NONERUN/zapman/internal/gui/backend"
	"github.com/NONERUN/zapman/internal/service"
	"github.com/NONERUN/zapman/internal/spec"
	"github.com/NONERUN/zapman/internal/tools/stratest"
)

// seen is the state of the computer while the fake tests run.
type seen struct {
	req     stratest.Request
	service bool
	run     string
	ipset   engine.IPSetMode
}

// fakeTester is a testRunner that keeps what it sees.
type fakeTester struct {
	e    *env
	got  *seen
	err  error
	feed func(stratest.Sink)
}

func (f *fakeTester) Run(_ context.Context, req stratest.Request, sink stratest.Sink) error {
	st, _ := f.e.b.Status(ctx)
	mode, _ := f.e.l.IPSetMode()
	f.got = &seen{req: req, service: st.HasService(), run: st.Running, ipset: mode}
	if f.feed != nil {
		f.feed(sink)
	}
	return f.err
}

// wiredEnv gives the env with the Tools of internal/tools and the fake
// tests.
func wiredEnv(t *testing.T) (*env, *wired, *fakeTester) {
	t.Helper()
	e := newEnv(t)
	w, ok := NewTools(e.b).(*wired)
	if !ok {
		t.Fatal("NewTools does not give *wired")
	}
	ft := &fakeTester{e: e}
	w.tester = func(engine.Layout, *spec.Catalog, config.Config) testRunner { return ft }
	e.b.SetTools(w)
	return e, w, ft
}

// sinkRec is a backend.TestSink that keeps all output.
type sinkRec struct {
	lines   []string
	results []backend.TestResult
	sums    []backend.TestSummary
	prog    []backend.TestProgress
}

func (s *sinkRec) Line(text string)                { s.lines = append(s.lines, text) }
func (s *sinkRec) Progress(p backend.TestProgress) { s.prog = append(s.prog, p) }
func (s *sinkRec) Strategy(r backend.TestResult)   { s.results = append(s.results, r) }
func (s *sinkRec) Summary(sum backend.TestSummary) { s.sums = append(s.sums, sum) }

func TestRunTestsRestoreRun(t *testing.T) {
	e, _, ft := wiredEnv(t)
	if err := e.b.Run(ctx, testStrategy, spec.Winws); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(e.l.IPSetPath())
	if err != nil {
		t.Fatal(err)
	}
	ft.err = context.Canceled
	req := backend.TestRequest{Type: backend.TestStandard, Strategies: []string{testStrategy}, Engine: spec.Winws}
	if err := e.b.RunTests(ctx, req, &sinkRec{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want the error of the tests", err)
	}
	if ft.got == nil || ft.got.run != "" || ft.got.service {
		t.Fatalf("the engine ran during the tests: %+v", ft.got)
	}
	if ft.got.req.Type != stratest.Standard || ft.got.req.Engine != spec.Winws || !slices.Equal(ft.got.req.Strategies, req.Strategies) {
		t.Errorf("request: %+v", ft.got.req)
	}
	after, _ := os.ReadFile(e.l.IPSetPath())
	if string(after) != string(before) {
		t.Error("the standard tests changed the ipset")
	}
	st, _ := e.b.Status(ctx)
	if st.Running != testStrategy || st.BypassName != "winws.exe" {
		t.Fatalf("the run did not start again: %+v", st)
	}
	if len(e.cmdLines) != 2 || e.cmdLines[0] != e.cmdLines[1] {
		t.Errorf("command lines: %q", e.cmdLines)
	}
}

// TestRunTestsSuspendFails: suspend stops the process of Run and then fails
// on a driver. RunTests starts the process of Run again.
func TestRunTestsSuspendFails(t *testing.T) {
	e, _, ft := wiredEnv(t)
	if err := e.b.Install(ctx, testStrategy, spec.Winws); err != nil {
		t.Fatal(err)
	}
	if err := e.b.Run(ctx, testStrategy, spec.Winws); err != nil {
		t.Fatal(err)
	}
	e.h.deleteErr = map[string]error{service.DriverServices[0]: errors.New("driver is locked")}
	req := backend.TestRequest{Type: backend.TestStandard, Engine: spec.Winws}
	if err := e.b.RunTests(ctx, req, &sinkRec{}); err == nil || !strings.Contains(err.Error(), "driver is locked") {
		t.Fatalf("got %v", err)
	}
	if ft.got != nil {
		t.Error("the tests ran")
	}
	st, _ := e.b.Status(ctx)
	if st.Running != testStrategy || !st.HasService() {
		t.Errorf("the run or the service is not back: %+v", st)
	}
}

func TestRunTestsDPIService(t *testing.T) {
	e, _, ft := wiredEnv(t)
	if err := e.b.Install(ctx, testStrategy, spec.Winws); err != nil {
		t.Fatal(err)
	}
	list := e.l.IPSetPath()
	if err := os.WriteFile(list, []byte("10.0.0.0/8\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	req := backend.TestRequest{Type: backend.TestDPI, Strategies: []string{"all"}, Engine: spec.Winws}
	if err := e.b.RunTests(ctx, req, &sinkRec{}); err != nil {
		t.Fatal(err)
	}
	if ft.got == nil || ft.got.service || ft.got.ipset != engine.IPSetAny || ft.got.req.Type != stratest.DPI {
		t.Fatalf("during the tests: %+v", ft.got)
	}
	if b, _ := os.ReadFile(list); string(b) != "10.0.0.0/8\n" {
		t.Errorf("ipset after the tests: %q", b)
	}
	if _, err := os.Stat(filepath.Join(e.l.User, TestIPSetBackup)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the test backup is still there: %v", err)
	}
	st, _ := e.b.Status(ctx)
	if st.Service != backend.ServiceRunning || st.Installed != testStrategy {
		t.Errorf("the service did not come back: %+v", st)
	}
}

func TestRunTestsLeftover(t *testing.T) {
	e, _, ft := wiredEnv(t)
	if err := os.MkdirAll(e.l.User, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.l.IPSetPath(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.l.User, TestIPSetBackup), []byte("1.2.3.4/32\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	req := backend.TestRequest{Type: backend.TestStandard, Engine: spec.Winws}
	if err := e.b.RunTests(ctx, req, &sinkRec{}); err != nil {
		t.Fatal(err)
	}
	if ft.got.ipset != engine.IPSetLoaded {
		t.Errorf("the earlier ipset did not come back before the tests: %v", ft.got.ipset)
	}
}

func TestRunTestsErrors(t *testing.T) {
	e, _, ft := wiredEnv(t)
	e.h.elevated = false
	req := backend.TestRequest{Type: backend.TestStandard, Engine: spec.Winws}
	if err := e.b.RunTests(ctx, req, &sinkRec{}); msgKey(err) != "AdminRequired" {
		t.Errorf("not elevated: %v", err)
	}
	e.h.elevated = true
	e.b.l.Bin = t.TempDir()
	if err := e.b.RunTests(ctx, req, &sinkRec{}); err == nil {
		t.Error("no engine files: no error")
	}
	if ft.got != nil {
		t.Error("the tests ran")
	}
}

func TestRunTestsSink(t *testing.T) {
	e, _, ft := wiredEnv(t)
	ft.feed = func(s stratest.Sink) {
		s.Line("head")
		s.Progress(stratest.Progress{Strategy: "a", N: 1, Of: 2, Done: 1, Steps: 3})
		s.Strategy(stratest.Result{Name: "a", Kind: stratest.KindFail, Error: "bad"})
		s.Strategy(stratest.Result{Name: "b", Kind: string(stratest.Standard), Targets: []stratest.Target{
			{Name: "x", HTTP: "OK", TLS12: "ERROR", TLS13: "UNSUP", Ping: "12ms"},
		}})
		s.Summary(stratest.Summary{Type: stratest.Standard, Best: "b", Rows: []stratest.SumRow{
			{Name: "b", OK: 1, Err: 2, Unsup: 3, PingOK: 4, PingFail: 5, Fail: 6, Blocked: 7},
		}})
	}
	rec := &sinkRec{}
	if err := e.b.RunTests(ctx, backend.TestRequest{Type: backend.TestStandard, Engine: spec.Winws}, rec); err != nil {
		t.Fatal(err)
	}
	want := []backend.TestResult{
		{Name: "a", Kind: "fail", Error: "bad"},
		{Name: "b", Kind: "standard", Targets: []backend.TestTarget{{Name: "x", HTTP: "OK", TLS12: "ERROR", TLS13: "UNSUP", Ping: "12ms"}}},
	}
	if !slices.Equal(rec.lines, []string{"head"}) || len(rec.results) != 2 || len(rec.sums) != 1 ||
		!slices.Equal(rec.prog, []backend.TestProgress{{Strategy: "a", N: 1, Of: 2, Done: 1, Steps: 3}}) {
		t.Fatalf("sink: %+v", rec)
	}
	for i := range want {
		if rec.results[i].Name != want[i].Name || rec.results[i].Kind != want[i].Kind ||
			rec.results[i].Error != want[i].Error || !slices.Equal(rec.results[i].Targets, want[i].Targets) {
			t.Errorf("result %d: %+v", i, rec.results[i])
		}
	}
	sum := rec.sums[0]
	if sum.Type != backend.TestStandard || sum.Best != "b" ||
		!slices.Equal(sum.Rows, []backend.TestSumRow{{Name: "b", OK: 1, Err: 2, Unsup: 3, PingOK: 4, PingFail: 5, Fail: 6, Blocked: 7}}) {
		t.Errorf("summary: %+v", sum)
	}
}

// allEngine is a stratest.Engine that gives all names of the catalog.
type allEngine struct {
	stratest.Engine
	cat *spec.Catalog
}

func (a allEngine) Names(spec.Engine) ([]string, error) { return a.cat.StrategyKeys() }

func TestSupportedEngine(t *testing.T) {
	e := newEnv(t)
	// The flowseal-z1/ strategies have the dialect desync: only winws
	// builds them. The flowseal-z2/ strategies have the dialect lua: only
	// winws2 builds them.
	cat, err := e.l.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	infos, _, err := backend.LoadCatalogInfo(e.l.Strategies)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := cat.StrategyKeys()
	for _, eng := range []spec.Engine{spec.Winws, spec.Winws2} {
		got, err := supportedEngine{Engine: allEngine{cat: cat}, cat: cat}.Names(eng)
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, in := range infos {
			if in.Supports(eng) {
				want = append(want, in.Name)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", eng, got, want)
		}
		z2 := 0
		for _, name := range all {
			var only spec.Engine
			switch {
			case strings.HasPrefix(name, "flowseal-z1/"):
				only = spec.Winws
			case strings.HasPrefix(name, "flowseal-z2/"):
				only = spec.Winws2
				z2++
			default:
				continue
			}
			if has := slices.Contains(got, name); has != (eng == only) {
				t.Errorf("%s: %s in the list is %v", eng, name, has)
			}
		}
		if z2 == 0 {
			t.Error("the catalog has no flowseal-z2/ strategies")
		}
	}
}
