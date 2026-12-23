package service

/*
#cgo LDFLAGS: -framework CoreFoundation -framework Security -lbsm
#cgo local_unsigned CFLAGS: -DRATASH_LOCAL_UNSIGNED
#include <Security/Security.h>
#include <bsm/libbsm.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <sys/sys_domain.h>
#include <sys/kern_control.h>
#include <unistd.h>
#include <string.h>

static SecRequirementRef ratashRequirement(int core) {
    SecRequirementRef requirement = NULL;
#ifdef RATASH_LOCAL_UNSIGNED
    if (core) return NULL;
    CFStringRef text = CFSTR("identifier \"ratash\"");
#else
#define RATASH_SIGNER "anchor apple generic " \
    "and certificate leaf[field.1.2.840.113635.100.6.1.13] exists " \
    "and certificate 1[field.1.2.840.113635.100.6.2.6] exists " \
    "and certificate leaf[subject.OU] = \"7XHD3254Y2\""
    CFStringRef text = core ? CFSTR(RATASH_SIGNER) : CFSTR(RATASH_SIGNER " and identifier \"ratash\"");
#endif
    if (SecRequirementCreateWithString(text, kSecCSDefaultFlags, &requirement) != errSecSuccess) return NULL;
    return requirement;
}

static const SecCSFlags validation = kSecCSStrictValidate | kSecCSNoNetworkAccess;
static const char executable[] = "/usr/local/bin/ratash";
static const char bundled[] = "/Applications/Ratash.app/Contents/Helpers/ratash";

static int ratashStaticIdentity(_GoString_ path, char *identifier) {
    SecRequirementRef req = ratashRequirement(identifier != NULL);
    if (!req) return 0;
    CFURLRef url = CFURLCreateFromFileSystemRepresentation(NULL, (const UInt8 *)_GoStringPtr(path), _GoStringLen(path), false);
    SecStaticCodeRef code = NULL;
    int valid = url && SecStaticCodeCreateWithPath(url, 0, &code) == errSecSuccess &&
        SecStaticCodeCheckValidity(code, validation | kSecCSCheckAllArchitectures, req) == errSecSuccess;
    if (valid && identifier) {
        CFDictionaryRef info = NULL;
        valid = SecCodeCopySigningInformation(code, kSecCSSigningInformation, &info) == errSecSuccess;
        CFStringRef name = info ? CFDictionaryGetValue(info, kSecCodeInfoIdentifier) : NULL;
        valid = valid && name && CFStringGetCString(name, identifier, 128, kCFStringEncodingUTF8);
        if (info) CFRelease(info);
    }
    if (code) CFRelease(code);
    if (url) CFRelease(url);
    CFRelease(req);
    return valid;
}

// A PID alone can be recycled. Bind the Security guest lookup to the exact
// audit token supplied by the kernel for this accepted Unix socket.
static int ratashGuest(int fd, pid_t pid, uid_t uid) {
    audit_token_t token;
    socklen_t size = sizeof(token);
    if (getsockopt(fd, SOL_LOCAL, LOCAL_PEERTOKEN, &token, &size) ||
        size != sizeof(token) || audit_token_to_pid(token) != pid || audit_token_to_euid(token) != uid)
        return 0;
    SecRequirementRef req = ratashRequirement(0);
    if (!req) return 0;
    CFNumberRef process = CFNumberCreate(NULL, kCFNumberSInt32Type, &pid);
    CFDataRef audit = CFDataCreate(NULL, (const UInt8 *)&token, sizeof(token));
    const void *keys[] = {kSecGuestAttributePid, kSecGuestAttributeAudit};
    const void *values[] = {process, audit};
    CFDictionaryRef attrs = process && audit ? CFDictionaryCreate(NULL, keys, values, 2,
        &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks) : NULL;
    SecCodeRef guest = NULL;
    SecStaticCodeRef code = NULL;
    CFURLRef url = NULL;
    UInt8 path[PATH_MAX];
    int valid = attrs && SecCodeCopyGuestWithAttributes(NULL, attrs, 0, &guest) == errSecSuccess &&
        SecCodeCheckValidity(guest, validation, req) == errSecSuccess &&
        SecCodeCopyStaticCode(guest, 0, &code) == errSecSuccess &&
        SecCodeCopyPath(code, 0, &url) == errSecSuccess &&
        CFURLGetFileSystemRepresentation(url, true, path, sizeof(path)) &&
#ifdef RATASH_LOCAL_UNSIGNED
        !strcmp((char *)path, executable);
#else
        (!strcmp((char *)path, executable) || !strcmp((char *)path, bundled));
#endif
    if (url) CFRelease(url);
    if (code) CFRelease(code);
    if (guest) CFRelease(guest);
    if (attrs) CFRelease(attrs);
    if (audit) CFRelease(audit);
    if (process) CFRelease(process);
    CFRelease(req);
    return valid;
}
*/
import "C"

import (
	"os"

	"golang.org/x/sys/unix"
)

const (
	helpers     = "/Applications/Ratash.app/Contents/Helpers"
	bundledCLI  = helpers + "/ratash"
	installRoot = "/Library/Application Support/ratash"
	corePath    = installRoot + "/bin/" + coreName
	socketPath  = "/var/run/ratash/core-service.sock"
	runtimeRoot = installRoot + "/runtime"
	geoPath     = installRoot + "/share/geodata"
)

var installedGeo = geoStore{geoPath, geoPath + "/cache-v1"}

func validHelper() bool  { return C.ratashStaticIdentity(bundledCLI, nil) != 0 }
func validInstall() bool { return C.ratashStaticIdentity(cliPath, nil) != 0 }

// The Security framework reads only the service's private copy during promotion.
func signedCoreID(path string) string {
	var id [128]C.char
	if C.ratashStaticIdentity(path, &id[0]) == 0 {
		return ""
	}
	return C.GoString(&id[0])
}

func preflight() error {
	fd, e := unix.Socket(C.PF_SYSTEM, unix.SOCK_DGRAM, C.SYSPROTO_CONTROL)
	if e != nil {
		switch e {
		case unix.EAFNOSUPPORT, unix.EPROTONOSUPPORT, unix.ENOPROTOOPT, unix.ENOTSUP:
			return ErrTUNUnsupported
		}
		return ErrTUNPermissionDenied
	}
	return unix.Close(fd)
}
func processStart(pid int) uint64 {
	info, e := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if e != nil || info == nil || info.Proc.P_pid != int32(pid) || info.Proc.P_stat == 5 {
		return 0
	}
	started := info.Proc.P_starttime
	return uint64(started.Sec)*1000000 + uint64(started.Usec)
}
func peerPID(fd int, uid uint32, cli os.FileInfo) int {
	cred, e := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	if e != nil || cred.Uid != uid {
		return 0
	}
	pid, e := unix.GetsockoptInt(fd, unix.SOL_LOCAL, unix.LOCAL_PEERPID)
	if e != nil || pid <= 0 {
		return 0
	}
	if cli != nil && C.ratashGuest(C.int(fd), C.pid_t(pid), C.uid_t(uid)) == 0 {
		return 0
	}
	return pid
}
func cloneFile(f *os.File, dest string) error {
	return unix.Fclonefileat(int(f.Fd()), unix.AT_FDCWD, dest, unix.CLONE_NOOWNERCOPY)
}
