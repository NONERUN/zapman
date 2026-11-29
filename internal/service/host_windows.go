package service

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/NONERUN/zapman/internal/tools/command"
)

// NewHost gives the Host of this computer. The tests must not use it: it
// changes the real services.
func NewHost() Host { return windowsHost{} }

type windowsHost struct{}

const servicesKey = `SYSTEM\CurrentControlSet\Services\`

func (windowsHost) Elevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// notInstalled changes ERROR_SERVICE_DOES_NOT_EXIST to ErrNotInstalled.
func notInstalled(name string, err error) error {
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return fmt.Errorf("%s: %w", name, ErrNotInstalled)
	}
	return err
}

// Query opens the SCM and the service only for a read, thus it does not
// need administrator rights.
func (windowsHost) Query(name string) (ServiceStatus, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return ServiceStatus{}, fmt.Errorf("open the service manager: %w", err)
	}
	defer windows.CloseServiceHandle(scm) //nolint:errcheck // a close of a read handle.
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return ServiceStatus{}, err
	}
	h, err := windows.OpenService(scm, n, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return ServiceStatus{}, notInstalled(name, err)
	}
	defer windows.CloseServiceHandle(h) //nolint:errcheck // a close of a read handle.
	var st windows.SERVICE_STATUS_PROCESS
	var need uint32
	if err := windows.QueryServiceStatusEx(h, windows.SC_STATUS_PROCESS_INFO,
		(*byte)(unsafe.Pointer(&st)), uint32(unsafe.Sizeof(st)), &need); err != nil { //nolint:gosec // G103: the API takes a pointer to SERVICE_STATUS_PROCESS as *byte.
		return ServiceStatus{}, err
	}
	code := st.Win32ExitCode
	if code == uint32(windows.ERROR_SERVICE_SPECIFIC_ERROR) {
		code = st.ServiceSpecificExitCode
	}
	return ServiceStatus{State: State(st.CurrentState), ExitCode: code, Pid: st.ProcessId}, nil
}

func connect() (*mgr.Mgr, error) {
	m, err := mgr.Connect()
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return nil, ErrNotElevated
	}
	return m, err
}

// withService opens the service name with all access and calls f.
func withService(name string, f func(s *mgr.Service) error) error {
	m, err := connect()
	if err != nil {
		return err
	}
	defer m.Disconnect() //nolint:errcheck // the result of f is the result.
	s, err := m.OpenService(name)
	if err != nil {
		return notInstalled(name, err)
	}
	defer s.Close() //nolint:errcheck // the result of f is the result.
	return f(s)
}

// ReadConfig opens the SCM and the service only for a read, thus it does
// not need administrator rights.
//
// The RPC of QueryServiceConfig (mgr.Service.Config) has a limit of 8 KB.
// The ImagePath of a strategy is frequently longer than 4096 characters.
// Then QueryServiceConfig fails with RPC_S_INVALID_BOUND ("The array bounds
// are invalid"), also with a large buffer; "sc qc zapret" fails in the same
// way. Then ReadConfig uses readLongConfig.
func (windowsHost) ReadConfig(name string) (Config, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return Config{}, fmt.Errorf("open the service manager: %w", err)
	}
	defer windows.CloseServiceHandle(scm) //nolint:errcheck // a close of a read handle.
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return Config{}, err
	}
	h, err := windows.OpenService(scm, n, windows.SERVICE_QUERY_CONFIG)
	if err != nil {
		return Config{}, notInstalled(name, err)
	}
	defer windows.CloseServiceHandle(h) //nolint:errcheck // a close of a read handle.
	s := &mgr.Service{Name: name, Handle: h}
	var c Config
	mc, err := s.Config()
	switch {
	case errors.Is(err, windows.RPC_S_INVALID_BOUND):
		if c, err = readLongConfig(h, name); err != nil {
			return Config{}, err
		}
	case err != nil:
		return Config{}, err
	default:
		c = Config{
			DisplayName:      mc.DisplayName,
			Description:      mc.Description,
			StartType:        mc.StartType,
			DelayedAutoStart: mc.DelayedAutoStart,
			ServiceType:      mc.ServiceType,
			ErrorControl:     mc.ErrorControl,
			LoadOrderGroup:   mc.LoadOrderGroup,
			Dependencies:     mc.Dependencies,
			StartName:        mc.ServiceStartName,
		}
	}
	if len(c.Dependencies) == 0 {
		c.Dependencies = nil
	}
	if c.Recovery, err = readRecovery(s); err != nil {
		return Config{}, fmt.Errorf("read the failure actions: %w", err)
	}
	return c, nil
}

// readRecovery reads the failure actions of the service s.
func readRecovery(s *mgr.Service) (Recovery, error) {
	var r Recovery
	actions, err := s.RecoveryActions()
	if err != nil {
		return r, err
	}
	for _, a := range actions {
		r.Actions = append(r.Actions, RecoveryAction{Type: uint32(a.Type), Delay: uint32(a.Delay.Milliseconds())}) //nolint:gosec // G115: the SCM gives a uint32 type and delay.
	}
	if r.ResetPeriod, err = s.ResetPeriod(); err != nil {
		return r, err
	}
	if r.RebootMessage, err = s.RebootMessage(); err != nil {
		return r, err
	}
	if r.Command, err = s.RecoveryCommand(); err != nil {
		return r, err
	}
	r.NonCrash, err = s.RecoveryActionsOnNonCrashFailures()
	return r, err
}

// writeRecovery writes the failure actions r of the service s. An empty r
// writes nothing: a new service has no failure actions.
func writeRecovery(s *mgr.Service, r *Recovery) error {
	if len(r.Actions) > 0 {
		actions := make([]mgr.RecoveryAction, 0, len(r.Actions))
		reboot := false
		for _, a := range r.Actions {
			actions = append(actions, mgr.RecoveryAction{Type: int(a.Type), Delay: time.Duration(a.Delay) * time.Millisecond})
			reboot = reboot || a.Type == windows.SC_ACTION_REBOOT
		}
		// ChangeServiceConfig2 needs SE_SHUTDOWN_NAME for SC_ACTION_REBOOT.
		// An administrator has it, but it is not enabled.
		if reboot {
			if err := enablePrivilege("SeShutdownPrivilege"); err != nil {
				return err
			}
		}
		if err := s.SetRecoveryActions(actions, r.ResetPeriod); err != nil {
			return err
		}
	}
	if r.RebootMessage != "" {
		if err := s.SetRebootMessage(r.RebootMessage); err != nil {
			return err
		}
	}
	if r.Command != "" {
		if err := s.SetRecoveryCommand(r.Command); err != nil {
			return err
		}
	}
	if r.NonCrash {
		return s.SetRecoveryActionsOnNonCrashFailures(true)
	}
	return nil
}

// enablePrivilege enables the privilege name in the token of the process.
func enablePrivilege(name string) error {
	var t windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &t); err != nil {
		return fmt.Errorf("open the process token: %w", err)
	}
	defer t.Close() //nolint:errcheck // a close of the token handle.
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	tp := windows.Tokenprivileges{PrivilegeCount: 1}
	tp.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	if err := windows.LookupPrivilegeValue(nil, n, &tp.Privileges[0].Luid); err != nil {
		return fmt.Errorf("find the %s privilege: %w", name, err)
	}
	// When the token does not have the privilege, AdjustTokenPrivileges
	// does not fail. Then the next call that needs the privilege gives
	// ERROR_PRIVILEGE_NOT_HELD.
	if err := windows.AdjustTokenPrivileges(t, false, &tp, 0, nil, nil); err != nil {
		return fmt.Errorf("enable the %s privilege: %w", name, err)
	}
	return nil
}

// readLongConfig reads the configuration of the service h without
// QueryServiceConfig. The start type and the display name come from the key
// of the service, and the description and the delayed start come from
// QueryServiceConfig2. The display name is the value of the key as it is:
// an indirect string ("@file,-id") stays indirect, and CreateService accepts
// it again.
func readLongConfig(h windows.Handle, name string) (Config, error) {
	var c Config
	b, err := queryConfig2(h, windows.SERVICE_CONFIG_DESCRIPTION)
	if err != nil {
		return Config{}, fmt.Errorf("read the description: %w", err)
	}
	c.Description = windows.UTF16PtrToString((*windows.SERVICE_DESCRIPTION)(unsafe.Pointer(&b[0])).Description) //nolint:gosec // G103: the buffer has a SERVICE_DESCRIPTION.
	b, err = queryConfig2(h, windows.SERVICE_CONFIG_DELAYED_AUTO_START_INFO)
	if err != nil {
		return Config{}, fmt.Errorf("read the delayed start: %w", err)
	}
	c.DelayedAutoStart = (*windows.SERVICE_DELAYED_AUTO_START_INFO)(unsafe.Pointer(&b[0])).IsDelayedAutoStartUp != 0 //nolint:gosec // G103: the buffer has a SERVICE_DELAYED_AUTO_START_INFO.

	k, err := registry.OpenKey(registry.LOCAL_MACHINE, servicesKey+name, registry.QUERY_VALUE)
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, fmt.Errorf("%s: %w", name, ErrNotInstalled)
	}
	if err != nil {
		return Config{}, err
	}
	defer k.Close() //nolint:errcheck // a close of a read key.
	start, _, err := k.GetIntegerValue("Start")
	if err != nil {
		return Config{}, fmt.Errorf("read Start: %w", err)
	}
	c.StartType = uint32(start) //nolint:gosec // G115: Start is a REG_DWORD.
	// The SCM shows the service name when the key has no DisplayName.
	c.DisplayName, _, err = k.GetStringValue("DisplayName")
	switch {
	case errors.Is(err, fs.ErrNotExist):
		c.DisplayName = name
	case err != nil:
		return Config{}, fmt.Errorf("read DisplayName: %w", err)
	}
	for _, f := range []struct {
		value string
		dst   *uint32
	}{{"Type", &c.ServiceType}, {"ErrorControl", &c.ErrorControl}} {
		v, _, err := k.GetIntegerValue(f.value)
		if err != nil {
			return Config{}, fmt.Errorf("read %s: %w", f.value, err)
		}
		*f.dst = uint32(v) //nolint:gosec // G115: the value is a REG_DWORD.
	}
	for _, f := range []struct {
		value string
		dst   *string
	}{{"Group", &c.LoadOrderGroup}, {"ObjectName", &c.StartName}} {
		s, _, err := k.GetStringValue(f.value)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return Config{}, fmt.Errorf("read %s: %w", f.value, err)
		}
		*f.dst = s
	}
	// QueryServiceConfig gives the services first and then the groups with
	// SC_GROUP_IDENTIFIER ("+").
	for _, f := range []struct{ value, prefix string }{{"DependOnService", ""}, {"DependOnGroup", "+"}} {
		list, _, err := k.GetStringsValue(f.value)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return Config{}, fmt.Errorf("read %s: %w", f.value, err)
		}
		for _, s := range list {
			if s != "" {
				c.Dependencies = append(c.Dependencies, f.prefix+s)
			}
		}
	}
	return c, nil
}

// multiSZ gives the strings as a list of strings that each end with a NUL,
// with one more NUL at the end. No strings give nil.
func multiSZ(list []string) (*uint16, error) {
	if len(list) == 0 {
		return nil, nil
	}
	var b []uint16
	for _, s := range list {
		u, err := windows.UTF16FromString(s)
		if err != nil {
			return nil, err
		}
		b = append(b, u...)
	}
	b = append(b, 0)
	return &b[0], nil
}

// optString gives nil for an empty string, else the string with a NUL.
func optString(s string) (*uint16, error) {
	if s == "" {
		return nil, nil
	}
	return windows.UTF16PtrFromString(s)
}

// queryConfig2 calls QueryServiceConfig2 for the level. It gives a buffer
// that is not empty. When the buffer is too small, it calls again with the
// size that the API gives.
func queryConfig2(h windows.Handle, level uint32) ([]byte, error) {
	n := uint32(1024)
	for {
		b := make([]byte, n)
		err := windows.QueryServiceConfig2(h, level, &b[0], n, &n)
		if err == nil {
			return b, nil
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) || n <= uint32(len(b)) { //nolint:gosec // G115: the buffer is less than 4 GB.
			return nil, err
		}
	}
}

// Create calls CreateService directly: mgr.CreateService puts the path and
// the arguments in quotes again.
func (windowsHost) Create(name, imagePath string, c *Config) error {
	m, err := connect()
	if err != nil {
		return err
	}
	defer m.Disconnect() //nolint:errcheck // the result of the create is the result.
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	d, err := windows.UTF16PtrFromString(c.DisplayName)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(imagePath)
	if err != nil {
		return err
	}
	start := c.StartType
	if start == 0 {
		start = StartAuto
	}
	typ := c.ServiceType
	if typ == 0 {
		typ = windows.SERVICE_WIN32_OWN_PROCESS
	}
	group, err := optString(c.LoadOrderGroup)
	if err != nil {
		return err
	}
	deps, err := multiSZ(c.Dependencies)
	if err != nil {
		return err
	}
	account, err := optString(c.StartName)
	if err != nil {
		return err
	}
	h, err := windows.CreateService(m.Handle, n, d, windows.SERVICE_ALL_ACCESS,
		typ, start, c.ErrorControl, p, group, nil, deps, account, nil)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(h) //nolint:errcheck // the service is made.
	if err := configure(name, h, c); err != nil {
		// Delete the service that is not complete: the next try makes it
		// again.
		_ = windows.DeleteService(h)
		return err
	}
	return nil
}

// configure writes the failure actions, the description and the delayed
// start of the service h that CreateService made.
func configure(name string, h windows.Handle, c *Config) error {
	if err := writeRecovery(&mgr.Service{Name: name, Handle: h}, &c.Recovery); err != nil {
		return fmt.Errorf("write the failure actions: %w", err)
	}
	desc, err := windows.UTF16PtrFromString(c.Description)
	if err != nil {
		return err
	}
	info := windows.SERVICE_DESCRIPTION{Description: desc}
	if err := windows.ChangeServiceConfig2(h, windows.SERVICE_CONFIG_DESCRIPTION, (*byte)(unsafe.Pointer(&info))); err != nil { //nolint:gosec // G103: the API takes a pointer to SERVICE_DESCRIPTION as *byte.
		return fmt.Errorf("write the description: %w", err)
	}
	if !c.DelayedAutoStart {
		return nil
	}
	delayed := windows.SERVICE_DELAYED_AUTO_START_INFO{IsDelayedAutoStartUp: 1}
	if err := windows.ChangeServiceConfig2(h, windows.SERVICE_CONFIG_DELAYED_AUTO_START_INFO, (*byte)(unsafe.Pointer(&delayed))); err != nil { //nolint:gosec // G103: the API takes a pointer to SERVICE_DELAYED_AUTO_START_INFO as *byte.
		return fmt.Errorf("write the delayed start: %w", err)
	}
	return nil
}

func (windowsHost) Delete(name string) error {
	return withService(name, func(s *mgr.Service) error {
		err := s.Delete()
		if errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
			return nil
		}
		return err
	})
}

func (windowsHost) Start(name string) error {
	return withService(name, func(s *mgr.Service) error {
		err := s.Start()
		if errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return nil
		}
		return err
	})
}

func (windowsHost) Stop(name string) error {
	return withService(name, func(s *mgr.Service) error {
		_, err := s.Control(svc.Stop)
		if errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return nil
		}
		return err
	})
}

func (windowsHost) ReadRecord(name string) (Record, error) {
	var r Record
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, servicesKey+name, registry.QUERY_VALUE)
	if errors.Is(err, fs.ErrNotExist) {
		return r, fmt.Errorf("%s: %w", name, ErrNotInstalled)
	}
	if err != nil {
		return r, err
	}
	defer k.Close() //nolint:errcheck // a close of a read key.
	str := func(v string) (string, error) {
		// GetStringValue does not expand REG_EXPAND_SZ.
		s, _, err := k.GetStringValue(v)
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		return s, err
	}
	var errs []error
	for _, f := range []struct {
		value string
		dst   *string
	}{
		{"ImagePath", &r.ImagePath},
		{ValueStrategy, &r.Strategy},
		{ValueVersion, &r.Version},
		{ValueHash, &r.Hash},
		{ValueLegacy, &r.Legacy},
	} {
		s, err := str(f.value)
		if err != nil {
			errs = append(errs, fmt.Errorf("read %s: %w", f.value, err))
		}
		*f.dst = s
	}
	games, _, err := k.GetStringsValue(ValueGames)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, fmt.Errorf("read %s: %w", ValueGames, err))
	}
	r.Games = games
	return r, errors.Join(errs...)
}

func (windowsHost) WriteRecord(name string, r *Record) error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, servicesKey+name, registry.SET_VALUE)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w", name, ErrNotInstalled)
	}
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return ErrNotElevated
	}
	if err != nil {
		return err
	}
	defer k.Close() //nolint:errcheck // the values are written.
	del := func(v string) error {
		if err := k.DeleteValue(v); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	var errs []error
	for _, f := range []struct{ value, s string }{
		{ValueStrategy, r.Strategy},
		{ValueVersion, r.Version},
		{ValueHash, r.Hash},
		{ValueLegacy, r.Legacy},
	} {
		if f.s == "" {
			err = del(f.value)
		} else {
			err = k.SetStringValue(f.value, f.s)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("write %s: %w", f.value, err))
		}
	}
	if len(r.Games) == 0 {
		err = del(ValueGames)
	} else {
		err = k.SetStringsValue(ValueGames, r.Games)
	}
	if err != nil {
		errs = append(errs, fmt.Errorf("write %s: %w", ValueGames, err))
	}
	return errors.Join(errs...)
}

// netsh runs System32\netsh.exe with args and no window.
func netsh(args ...string) ([]byte, error) {
	exe := command.System32("netsh.exe")
	cmd := exec.Command(exe, args...) //nolint:gosec // G204: the args are constants of this file.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("netsh %s: %w: %s", strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return out, nil
}

func (windowsHost) TCPShowGlobal() ([]byte, error) {
	return netsh("interface", "tcp", "show", "global")
}

func (windowsHost) TCPEnableTimestamps() error {
	_, err := netsh("interface", "tcp", "set", "global", "timestamps=enabled")
	return err
}

// engineExes are the processes that KillEngines stops.
var engineExes = []string{"winws.exe", "winws2.exe"}

// killWait is the time in milliseconds that KillEngines waits for each
// process to stop.
const killWait = 5000

// EngineProcesses gives the winws.exe and winws2.exe processes of this
// computer. It does not need administrator rights.
func EngineProcesses() ([]EngineProcess, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap) //nolint:errcheck // a close of a snapshot.
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	var list []EngineProcess
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		exe := windows.UTF16ToString(e.ExeFile[:])
		for _, n := range engineExes {
			if strings.EqualFold(exe, n) {
				list = append(list, EngineProcess{Exe: n, Pid: e.ProcessID})
			}
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return list, nil
}

func (windowsHost) KillEngines() (int, error) {
	procs, err := EngineProcesses()
	if err != nil {
		return 0, err
	}
	var errs []error
	killed := 0
	for _, p := range procs {
		pid := p.Pid
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, pid)
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			continue // the process stopped
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("open process %d: %w", pid, err))
			continue
		}
		if err := windows.TerminateProcess(h, 1); err != nil {
			errs = append(errs, fmt.Errorf("stop process %d: %w", pid, err))
		} else {
			killed++
			_, _ = windows.WaitForSingleObject(h, killWait)
		}
		_ = windows.CloseHandle(h)
	}
	return killed, errors.Join(errs...)
}
