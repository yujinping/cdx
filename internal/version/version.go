// Package version holds the build version shown in the UI and /api/health.
package version

// Version is overridable at build time with -ldflags "-X .../internal/version.Version=...".
var Version = "0.16.16"
