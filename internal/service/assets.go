package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	maxGeo      = 32 << 20
	maxBinary   = 128 << 20
	maxConfig   = 64 << 20
	maxProvider = 16 << 20
	maxManifest = 64 << 10
)

var (
	ErrTUNPermissionDenied = errors.New("TUN capability is unavailable for the Managed Core")
	ErrTUNUnsupported      = errors.New("TUN is unsupported on this platform")
	ErrUnavailable         = errors.New("Core service unavailable")
	ErrValidation          = errors.New("Core configuration validation failed")
	ErrGeo                 = errors.New("Geo data unavailable")
	errInvalid             = errors.New("invalid Core runtime bundle")
)

type asset struct {
	Name string `json:"file_name"`
	Size int64  `json:"size"`
	SHA  string `json:"sha256"`
}

func hexDigest(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }
func validDigest(s string) bool {
	_, err := hex.DecodeString(s)
	return err == nil && len(s) == 64 && s == strings.ToLower(s)
}

func requireDirectory(path string) error {
	fi, e := os.Lstat(path)
	if e != nil || !fi.IsDir() || !trusted(fi) {
		return os.ErrPermission
	}
	return nil
}

func ensureDirectory(path string, mode os.FileMode) error {
	if requireDirectory(filepath.Dir(path)) != nil {
		return os.ErrPermission
	}
	if e := os.Mkdir(path, mode); e != nil && !os.IsExist(e) {
		return e
	}
	if e := requireDirectory(path); e != nil {
		return e
	}
	return os.Chmod(path, mode)
}

func openAsset(path string, limit int64) (*os.File, error) {
	fi, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !fi.Mode().IsRegular() || !trusted(fi) || fi.Size() < 1 || fi.Size() > limit {
		return nil, errInvalid
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	actual, e := f.Stat()
	if e != nil || !os.SameFile(fi, actual) {
		f.Close()
		return nil, errInvalid
	}
	return f, nil
}

func readAsset(path string, limit int64) ([]byte, error) {
	f, e := openAsset(path, limit)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(data)) > limit {
		return nil, errInvalid
	}
	return data, nil
}

func readJSON(path string, target any) error {
	raw, e := readAsset(path, 8192)
	if e != nil {
		return e
	}
	return json.Unmarshal(raw, target)
}

func syncDir(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}

// Geo cache files must be readable by the unprivileged validator even with
// the service's restrictive umask. Only the service replaces the index.
func publishJSON(path string, v any) error {
	d := filepath.Dir(path)
	f, e := os.CreateTemp(d, ".publish-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(v)
	if e == nil {
		e = f.Chmod(0644)
	}
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return e
	}
	return syncDir(d)
}

func hashFile(f *os.File, limit int64) (asset, error) {
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(f, limit+1))
	if e != nil || n < 1 || n > limit {
		return asset{}, errInvalid
	}
	return asset{filepath.Base(f.Name()), n, hex.EncodeToString(h.Sum(nil))}, nil
}

func identify(path string, limit int64) (asset, error) {
	f, e := openAsset(path, limit)
	if e != nil {
		return asset{}, e
	}
	defer f.Close()
	return hashFile(f, limit)
}

func verifyFile(root string, a asset) error {
	f, e := openAsset(filepath.Join(root, a.Name), a.Size)
	if e != nil {
		return e
	}
	defer f.Close()
	got, e := hashFile(f, a.Size)
	if e != nil || got.Size != a.Size || got.SHA != a.SHA {
		return errInvalid
	}
	return nil
}

// Never hard-link a live Core's files to an installed asset or a rollback
// snapshot. Clone only an already-open trusted source and verify the result.
func stageAsset(src, dir string, a asset, mode os.FileMode) error {
	f, e := openAsset(filepath.Join(src, a.Name), a.Size)
	if e != nil {
		return e
	}
	defer f.Close()
	dest := filepath.Join(dir, a.Name)
	if cloneFile(f, dest) == nil {
		if e = os.Chmod(dest, mode); e != nil {
			return e
		}
		// A validator's temporary directory belongs to the desktop user, so check
		// the cloned contents directly rather than treating it as a trusted root.
		cloned, e := os.Open(dest)
		if e != nil {
			return e
		}
		defer cloned.Close()
		got, e := hashFile(cloned, a.Size)
		if e != nil || got != a {
			return errInvalid
		}
		return nil
	}
	out, e := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
	if e != nil {
		return e
	}
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(out, h), io.LimitReader(f, a.Size+1))
	if e == nil && (n != a.Size || hex.EncodeToString(h.Sum(nil)) != a.SHA) {
		e = errInvalid
	}
	if e == nil {
		e = out.Chmod(mode)
	}
	if e == nil {
		e = out.Sync()
	}
	if closeErr := out.Close(); e == nil {
		e = closeErr
	}
	return e
}
