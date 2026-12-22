package loghistory

import (
	"bufio"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type logFile struct {
	path, day  string
	size       int64
	compressed bool
}

// Only manage exact daily names. Never follow a link or clean unrelated files.
func (s *Store) files() ([]logFile, error) {
	info, err := os.Lstat(s.dir)
	if err != nil || !info.IsDir() {
		return nil, os.ErrPermission
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var files []logFile
	for _, entry := range entries {
		name := entry.Name()
		base, gz := strings.CutSuffix(name, ".gz")
		day, ok := strings.CutSuffix(base, ".log")
		if !ok {
			continue
		}
		if _, err := time.Parse(time.DateOnly, day); err != nil {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil, os.ErrPermission
		}
		files = append(files, logFile{filepath.Join(s.dir, name), day, info.Size(), gz})
	}
	return files, nil
}

func (s *Store) removeStage() error {
	err := os.Remove(filepath.Join(s.dir, ".rotate"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Store) maintain(now time.Time) error {
	if s.day == "" {
		if err := s.removeStage(); err != nil {
			return err
		}
	}
	files, err := s.files()
	if err != nil {
		return err
	}
	today := now.Format(time.DateOnly)
	oldest := now.AddDate(0, 0, 1-s.policy.Days).Format(time.DateOnly)
	var total int64
	for i := range files {
		f := &files[i]
		if f.day < oldest {
			if err := os.Remove(f.path); err != nil {
				return err
			}
			f.size = 0
			continue
		}
		if f.day < today && !f.compressed {
			// A crash after publishing the gzip may leave the complete original.
			if i+1 < len(files) && files[i+1].day == f.day {
				files[i+1].size = 0
			}
			if err := f.replace(true, 0); err != nil {
				return err
			}
		}
		total += f.size
	}
	limit := int64(s.policy.MaxMB) << 20
	for _, f := range files {
		if total <= limit {
			break
		}
		if f.size == 0 {
			continue
		}
		if f.day == today && !f.compressed && f.size > limit {
			// Keep the newest complete lines and leave room for another batch.
			return f.replace(false, limit*3/4)
		}
		if err := os.Remove(f.path); err != nil {
			return err
		}
		total -= f.size
	}
	return nil
}

// Publish a complete replacement in the same directory before removing the
// original. The fixed staging name belongs to the single archive writer.
func (f *logFile) replace(compress bool, keep int64) error {
	in, err := os.Open(f.path)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := filepath.Join(filepath.Dir(f.path), ".rotate")
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	dst := f.path
	if compress {
		dst += ".gz"
		w, _ := gzip.NewWriterLevel(out, gzip.BestSpeed)
		_, err = io.Copy(w, in)
		err = errors.Join(err, w.Close())
	} else {
		if _, err = in.Seek(f.size-keep, io.SeekStart); err == nil {
			r := bufio.NewReader(in)
			for {
				_, err = r.ReadSlice('\n')
				if err != bufio.ErrBufferFull {
					break
				}
			}
			if err == nil {
				_, err = io.Copy(out, r)
			}
		}
	}
	in.Close()
	if err == nil {
		err = out.Sync()
	}
	err = errors.Join(err, out.Close())
	if err != nil {
		return err
	}
	if err = os.Rename(tmp, dst); err != nil {
		return err
	}
	if compress {
		if err = os.Remove(f.path); err != nil {
			return err
		}
	}
	info, err := os.Stat(dst)
	if err != nil {
		return err
	}
	f.path, f.size, f.compressed = dst, info.Size(), compress
	return nil
}
