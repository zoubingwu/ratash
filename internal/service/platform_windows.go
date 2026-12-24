package service

import (
	"context"
	"crypto/rand"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	installRoot = `C:\Program Files\Ratash`
	cliPath     = installRoot + `\ratash.exe`
	coreName    = "ratash-mihomo.exe"
	corePath    = installRoot + `\` + coreName
	runtimeRoot = installRoot + `\service\runtime`
	serviceName = "RatashCore"
	pipeName    = `\\.\pipe\ratash-service-v1`
)

var installedGeo = geoStore{installRoot + `\geodata`, installRoot + `\geodata\cache-v1`}

func controller(string) string              { return `\\.\pipe\ratash-core-` + rand.Text() }
func grantController(string, uint32) error  { return nil }
func removeController(string, uint32) error { return nil }
func preflight() error {
	account, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil || !account.User.Sid.IsWellKnown(windows.WinLocalSystemSid) {
		return ErrTUNPermissionDenied
	}
	return nil
}
func trusted(fi os.FileInfo) bool {
	data, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0
}

func ownerSID() string {
	b, e := readAsset(installRoot+`\owner.sid`, 256)
	if e != nil {
		return ""
	}
	value := strings.TrimSpace(string(b))
	sid, e := windows.StringToSid(value)
	if e != nil || len(value) > 184 || sid.String() != value {
		return ""
	}
	return value
}
func descriptor(sid string) string {
	return "D:P(A;;GA;;;S-1-5-18)(A;;0x12019b;;;" + sid + ")"
}
func validInstall() bool {
	if preflight() != nil || requireDirectory(installRoot) != nil {
		return false
	}
	return installedImage(windows.CurrentProcess(), nil)
}

type handler struct{ parent context.Context }

func runInstalled(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return os.ErrInvalid
	}
	return svc.Run(serviceName, handler{ctx})
}

func (h handler) Execute(_ []string, actions <-chan svc.ChangeRequest, notify chan<- svc.Status) (bool, uint32) {
	st := svc.Status{State: svc.StartPending, WaitHint: 30000}
	notify <- st
	ctx, cancel := context.WithCancel(h.parent)
	defer cancel()
	sid := ownerSID()
	if sid == "" {
		return false, 1
	}
	s := server{sid: sid}
	ready := make(chan struct{})
	finished := make(chan error, 1)
	go func() { finished <- s.serve(ctx, func() { close(ready) }) }()
	for {
		select {
		case <-ready:
			ready = nil
			st = svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
			notify <- st
		case req, ok := <-actions:
			if !ok || req.Cmd == svc.Stop || req.Cmd == svc.Shutdown {
				notify <- svc.Status{State: svc.StopPending, WaitHint: 30000}
				cancel()
				if <-finished != nil {
					return false, 1
				}
				return false, 0
			}
			if req.Cmd == svc.Interrogate {
				notify <- st
			}
		case e := <-finished:
			if e != nil {
				return false, 1
			}
			return false, 0
		}
	}
}

func (s *server) listen() (net.Listener, error) {
	return winio.ListenPipe(pipeName, &winio.PipeConfig{SecurityDescriptor: descriptor(s.sid), InputBufferSize: 65536, OutputBufferSize: 65536})
}

func installedImage(process windows.Handle, expected os.FileInfo) bool {
	buf := make([]uint16, 32768)
	size := uint32(len(buf))
	if windows.QueryFullProcessImageName(process, 0, &buf[0], &size) != nil {
		return false
	}
	path := windows.UTF16ToString(buf[:size])
	if !strings.EqualFold(path, cliPath) {
		return false
	}
	fi, e := os.Lstat(path)
	return e == nil && fi.Mode().IsRegular() && trusted(fi) && (expected == nil || os.SameFile(fi, expected))
}
func creation(h windows.Handle) uint64 {
	var created, exit, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exit, &kernel, &user) != nil || exit.HighDateTime != 0 || exit.LowDateTime != 0 {
		return 0
	}
	return uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime)
}
func processStart(pid int) uint64 {
	h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if e != nil {
		return 0
	}
	defer windows.CloseHandle(h)
	return creation(h)
}
func pipeHandle(c net.Conn) windows.Handle {
	if fd, ok := c.(interface{ Fd() uintptr }); ok {
		return windows.Handle(fd.Fd())
	}
	return windows.InvalidHandle
}
func (s *server) authorize(c net.Conn) (identity, error) {
	var pid uint32
	if windows.GetNamedPipeClientProcessId(pipeHandle(c), &pid) != nil || pid == 0 {
		return identity{}, os.ErrPermission
	}
	h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if e != nil {
		return identity{}, e
	}
	defer windows.CloseHandle(h)
	var token windows.Token
	if e = windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token); e != nil {
		return identity{}, e
	}
	defer token.Close()
	owner, e := token.GetTokenUser()
	if e != nil || owner.User.Sid.String() != s.sid || !installedImage(h, s.cli) {
		return identity{}, os.ErrPermission
	}
	return identity{1, int(pid), creation(h)}, nil
}

func connect(ctx context.Context) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	c, e := winio.DialPipeAccessImpLevel(ctx, pipeName, 0x12019b, winio.PipeImpLevelIdentification)
	if e != nil {
		return nil, e
	}
	var pid uint32
	if windows.GetNamedPipeServerProcessId(pipeHandle(c), &pid) != nil || pid == 0 || !isService(pid) {
		c.Close()
		return nil, os.ErrPermission
	}
	return c, nil
}
func isService(pid uint32) bool {
	manager, e := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if e != nil {
		return false
	}
	defer windows.CloseServiceHandle(manager)
	name, e := windows.UTF16PtrFromString(serviceName)
	if e != nil {
		return false
	}
	h, e := windows.OpenService(manager, name, windows.SERVICE_QUERY_STATUS)
	if e != nil {
		return false
	}
	service := mgr.Service{Handle: h, Name: serviceName}
	defer service.Close()
	st, e := service.Query()
	return e == nil && st.State == svc.Running && st.ProcessId == pid
}

func windowsEnvironment() []string {
	return []string{"SystemRoot=" + os.Getenv("SystemRoot"), "TEMP=" + os.TempDir(), "TMP=" + os.TempDir()}
}

// The trial runs as the Supervisor user, who must create server pipe instances.
// The managed Core runs as SYSTEM and grants the installed owner client access.
func trialEnvironment() ([]string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return append(windowsEnvironment(), "LISTEN_NAMEDPIPE_SDDL=D:P(A;;GA;;;"+user.User.Sid.String()+")"), nil
}

func cleanEnvironment() []string {
	env := windowsEnvironment()
	if sid := ownerSID(); sid != "" {
		env = append(env, "LISTEN_NAMEDPIPE_SDDL="+descriptor(sid))
	}
	return env
}
func configureCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}
func terminate(p *os.Process) { p.Kill() }
func containGuardian() error {
	if ownerSID() == "" {
		return os.ErrPermission
	}
	job, e := windows.CreateJobObject(nil, nil)
	if e != nil {
		return e
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	// SetInformationJobObject consumes this fixed Win32 record synchronously.
	_, e = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if e == nil {
		e = windows.AssignProcessToJobObject(job, windows.CurrentProcess())
	}
	if e != nil {
		windows.CloseHandle(job)
	}
	// The guardian deliberately holds the only non-inheritable job handle until
	// exit. Its future Core child is attached at creation, before it can run.
	return e
}
