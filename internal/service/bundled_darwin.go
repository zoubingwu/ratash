//go:build !local_unsigned

package service

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/zoubingwu/ratash"
)

// LaunchBundledCLI forwards only the installed owner's unprivileged commands.
// The service authenticates the running guest independently on every connection.
func LaunchBundledCLI() error {
	exe, err := os.Executable()
	if err != nil || exe != cliPath || os.Geteuid() == 0 || os.Getuid() != os.Geteuid() {
		return nil
	}
	dir, err := os.Lstat(helpers)
	if err != nil || !dir.IsDir() || ownerID(dir) != uint32(os.Geteuid()) {
		return nil
	}
	file, err := os.Lstat(bundledCLI)
	if err != nil || !file.Mode().IsRegular() || !validHelper() {
		return os.ErrPermission
	}
	return syscall.Exec(bundledCLI, append([]string{bundledCLI}, os.Args[1:]...), os.Environ())
}

const corePrefix = "io.ratash.mihomo."

func bundledCore(hello *request) (func(io.Writer) error, error) {
	exe, err := os.Executable()
	if err != nil || exe != bundledCLI {
		return nil, nil
	}
	if strings.HasSuffix(signedCoreID(corePath), "."+ratash.Version) {
		return nil, nil
	}
	path := filepath.Join(helpers, coreName)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > maxBinary {
		return nil, ErrUnavailable
	}
	hello.CoreSize = info.Size()
	return func(w io.Writer) error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.CopyN(w, f, info.Size())
		return err
	}, nil
}

// The signed identifier binds a Core to both its service policy and release.
func coreVersion(id string) (string, []uint32, bool) {
	suffix, ok := strings.CutPrefix(id, corePrefix)
	policy, version, found := strings.Cut(suffix, ".")
	if !ok || !found || !validDigest(policy) {
		return "", nil, false
	}
	var major, minor, patch uint32
	if _, err := fmt.Sscanf(version, "%d.%d.%d", &major, &minor, &patch); err != nil ||
		fmt.Sprintf("%d.%d.%d", major, minor, patch) != version {
		return "", nil, false
	}
	return policy, []uint32{major, minor, patch}, true
}

// Only the exclusive opening session can replace the installed Core. Never
// open a user path as root or run the candidate before checking its signature.
func (s *server) installCore(r io.Reader, size int64) error {
	if requireDirectory(filepath.Dir(corePath)) != nil {
		return os.ErrPermission
	}
	a, err := promoteCore(corePath, r, size, signedCoreID)
	if err == nil {
		s.binary = a
	}
	return err
}

func promoteCore(path string, r io.Reader, size int64, signer func(string) string) (asset, error) {
	if size < 1 || size > maxBinary {
		return asset{}, errInvalid
	}
	policy, installed, ok := coreVersion(signer(path))
	if !ok {
		return asset{}, errInvalid
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".core-*")
	if err != nil {
		return asset{}, err
	}
	defer os.Remove(f.Name())
	if _, err = io.CopyN(f, r, size); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return asset{}, err
	}
	nextPolicy, next, ok := coreVersion(signer(f.Name()))
	if !ok || nextPolicy != policy || slices.Compare(next, installed) <= 0 {
		return asset{}, errInvalid
	}
	if err = os.Chmod(f.Name(), 0755); err != nil {
		return asset{}, err
	}
	file, err := os.Open(f.Name())
	if err != nil {
		return asset{}, err
	}
	defer file.Close()
	a, err := hashFile(file, maxBinary)
	if err != nil {
		return asset{}, err
	}
	a.Name = coreName
	if err = os.Rename(f.Name(), path); err != nil {
		return asset{}, err
	}
	return a, nil
}
