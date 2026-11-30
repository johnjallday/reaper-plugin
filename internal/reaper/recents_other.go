//go:build !darwin

package reaper

import "context"

// ReadRecentsConfig reads nothing: the plugin ships for macOS only, and the
// list's format was observed nowhere else.
func (unsupportedPlatformProbe) ReadRecentsConfig(context.Context) ([]byte, bool) {
	return nil, false
}
