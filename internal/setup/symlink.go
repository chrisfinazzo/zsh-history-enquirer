package setup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const (
	maxSymlinkHops = 40
	fileModeConfig = os.FileMode(0o644)
	dirModeConfig  = os.FileMode(0o755)
)

// resolveSymlinkTarget inspects path with os.Lstat and resolves symlinks
// (including chained and dangling symlinks) to the ultimate target file path
// without modifying any symlink along the chain.
func resolveSymlinkTarget(path string) (resolved string, wasSymlink bool, err error) {
	info, lerr := os.Lstat(path)
	if errors.Is(lerr, os.ErrNotExist) {
		return path, false, nil
	}
	if lerr != nil {
		return "", false, lerr
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return path, false, nil
	}

	evalPath, evalErr := filepath.EvalSymlinks(path)
	if evalErr == nil {
		return evalPath, true, nil
	}
	if !errors.Is(evalErr, os.ErrNotExist) {
		return "", true, evalErr
	}

	danglingTarget, followErr := followDanglingSymlink(path)
	if followErr != nil {
		return "", true, followErr
	}
	return danglingTarget, true, nil
}

// followDanglingSymlink walks os.Readlink hops (bounded by maxSymlinkHops)
// when filepath.EvalSymlinks fails with os.ErrNotExist due to a missing final
// target, resolving relative links against each link's directory.
func followDanglingSymlink(start string) (string, error) {
	cur := start
	for range maxSymlinkHops {
		info, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			return cur, nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return cur, nil
		}

		target, err := os.Readlink(cur)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) {
			cur = filepath.Clean(target)
		} else {
			cur = filepath.Clean(filepath.Join(filepath.Dir(cur), target))
		}
	}
	return "", fmt.Errorf("too many symlink levels resolving %s", start)
}

// atomicWriteFile atomically replaces target by writing to a sibling temp file,
// preserving existing permissions (or fileModeConfig if target does not exist),
// syncing to disk, and renaming directly over target.
//
// Callers must pass the resolved symlink target rather than the symlink path so
// os.Rename never replaces a symlink with a regular file.
func atomicWriteFile(target string, data []byte) (retErr error) {
	mode := fileModeConfig
	if st, err := os.Stat(target); err == nil {
		mode = st.Mode().Perm()
		// Opening O_WRONLY without O_TRUNC respects explicit read-only file
		// permissions (e.g. 0444) that a sibling os.Rename would otherwise bypass.
		f, openErr := os.OpenFile(target, os.O_WRONLY, 0) //nolint:gosec // G304: verifying write permission on resolved target path
		if openErr != nil {
			return openErr
		}
		if closeErr := f.Close(); closeErr != nil {
			return closeErr
		}
	}

	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, dirModeConfig); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".zshireki-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			if closeErr := tmp.Close(); closeErr != nil && retErr == nil {
				retErr = closeErr
			}
			if rmErr := os.Remove(tmpName); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) && retErr == nil {
				retErr = rmErr
			}
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	committed = true
	return nil
}

// isPermissionError reports whether err is a permission, sandbox, or
// read-only filesystem error that setup reports as manual-required.
func isPermissionError(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, os.ErrPermission) ||
		errors.Is(err, syscall.EPERM) ||
		errors.Is(err, syscall.EACCES) ||
		errors.Is(err, syscall.EROFS)
}

// atomicSymlink points path at target by renaming a fresh sibling symlink over
// it, so readers never see a missing or half-written entry.
func atomicSymlink(path, target string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, dirModeConfig); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".zshireki-link-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Remove(tmpName); err != nil {
		return err
	}
	if err := os.Symlink(target, tmpName); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		if rmErr := os.Remove(tmpName); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return errors.Join(err, rmErr)
		}
		return err
	}
	return nil
}
