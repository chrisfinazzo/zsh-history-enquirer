package version

import (
	"fmt"
	"runtime/debug"
)

const (
	defaultVersion = "dev"
	defaultUnknown = "unknown"
	shortCommitLen = 7
)

// These variables are populated at link time via -ldflags -X.
var (
	version = defaultVersion
	commit  = defaultUnknown
	date    = defaultUnknown
)

// Info describes the build version, VCS revision, and build timestamp.
type Info struct {
	Version string
	Commit  string
	Date    string
}

// Get returns the active build metadata, falling back to runtime/debug build
// info when ldflags were not injected.
func Get() Info {
	var bi *debug.BuildInfo
	if version == defaultVersion {
		if info, ok := debug.ReadBuildInfo(); ok {
			bi = info
		}
	}
	return resolve(version, commit, date, bi)
}

// String formats build metadata as "zshireki <version> (<commit> <date>)".
func (i Info) String() string {
	return fmt.Sprintf("zshireki %s (%s %s)", i.Version, i.Commit, i.Date)
}

func resolve(ver, rev, buildDate string, bi *debug.BuildInfo) Info {
	info := Info{
		Version: normalizeVersion(ver),
		Commit:  shortenCommit(rev),
		Date:    buildDate,
	}
	if info.Version != defaultVersion || bi == nil {
		return info
	}

	if bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		info.Version = normalizeVersion(bi.Main.Version)
	}

	for _, setting := range bi.Settings {
		switch setting.Key {
		case "vcs.revision":
			if info.Commit == defaultUnknown && setting.Value != "" {
				info.Commit = shortenCommit(setting.Value)
			}
		case "vcs.time":
			if info.Date == defaultUnknown && setting.Value != "" {
				info.Date = setting.Value
			}
		}
	}

	return info
}

// normalizeVersion strips a leading "v" from SemVer-like strings so GoReleaser,
// Taskfile, and `go install` builds report identical versions.
func normalizeVersion(ver string) string {
	if len(ver) >= 2 && ver[0] == 'v' && ver[1] >= '0' && ver[1] <= '9' {
		return ver[1:]
	}
	return ver
}

func shortenCommit(rev string) string {
	if len(rev) > shortCommitLen {
		return rev[:shortCommitLen]
	}
	return rev
}
