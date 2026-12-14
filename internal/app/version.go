package app

import "runtime/debug"

// ResolveVersion returns the version to report. A version stamped in at
// link time (release and edge builds) wins. Otherwise, for a plain
// `go install module@vX.Y.Z`, it falls back to the module version Go
// records in the binary; failing that it returns stamped unchanged.
func ResolveVersion(stamped string) string {
	info, ok := debug.ReadBuildInfo()
	return versionFrom(stamped, info, ok)
}

// versionFrom is ResolveVersion with the build info passed in, for tests.
func versionFrom(stamped string, info *debug.BuildInfo, ok bool) string {
	if stamped != "dev" || !ok || info == nil {
		return stamped
	}
	// Go records "(devel)" when it has no version, e.g. -buildvcs=false.
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	return stamped
}
