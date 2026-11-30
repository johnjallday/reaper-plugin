//go:build darwin

package reaper

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeRecentsConfig(t *testing.T, folder, content string) string {
	t.Helper()
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, recentsConfigName)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func (m *profileMachine) recents() (string, bool) {
	data, ok := m.probe.ReadRecentsConfig(context.Background())
	return string(data), ok
}

func (m *profileMachine) wantRecents(want string) {
	m.t.Helper()
	if got, ok := m.recents(); !ok || got != want {
		m.t.Fatalf("read %q, %v; want %q", got, ok, want)
	}
}

func (m *profileMachine) wantNoRecents(why string) {
	m.t.Helper()
	if got, ok := m.recents(); ok || got != "" {
		m.t.Fatalf("%s: read %q", why, got)
	}
}

func TestReadRecentsConfigUsesThePerUserConfiguration(t *testing.T) {
	machine := newProfileMachine(t)
	config := recentsConfig("1", recentsA)
	machine.wantNoRecents("nothing is installed and nothing is configured")
	writeRecentsConfig(t, machine.userResource(), config)
	machine.wantNoRecents("configured, but no application bundle")

	machine.install(machine.system, "7.83")
	machine.wantRecents(config)

	// A bundle in the user's own Applications folder is the same installation
	// kind, and a second bundle adds no configuration.
	other := newProfileMachine(t)
	other.install(filepath.Join(other.home, "Applications"), "7.83")
	other.wantNoRecents("installed, never configured")
	writeRecentsConfig(t, other.userResource(), config)
	other.wantRecents(config)
	other.install(other.system, "7.83")
	other.wantRecents(config)
}

func TestReadRecentsConfigUsesTheConfigurationBesideAPortableBundle(t *testing.T) {
	machine := newProfileMachine(t)
	config := recentsConfig("1", recentsB)
	machine.install(machine.system, "7.83")
	writeRecentsConfig(t, machine.system, config)
	machine.wantRecents(config)

	user := newProfileMachine(t)
	applications := filepath.Join(user.home, "Applications")
	user.install(applications, "7.83")
	writeRecentsConfig(t, applications, config)
	user.wantRecents(config)

	// The profile read reports the system installation, whose settings would be
	// the per-user ones; the other folder's configuration is not its own.
	user.install(user.system, "7.83")
	user.wantNoRecents("the only configuration belongs to the other bundle")
}

func TestReadRecentsConfigRefusesMoreThanOneConfiguration(t *testing.T) {
	config := recentsConfig("1", recentsA)
	for name, folders := range map[string]func(*profileMachine) []string{
		"portable and per-user":     func(m *profileMachine) []string { return []string{m.system, m.userResource()} },
		"both Applications folders": func(m *profileMachine) []string { return []string{m.system, filepath.Join(m.home, "Applications")} },
		"user portable and per-user": func(m *profileMachine) []string {
			return []string{filepath.Join(m.home, "Applications"), m.userResource()}
		},
	} {
		t.Run(name, func(t *testing.T) {
			machine := newProfileMachine(t)
			machine.install(machine.system, "7.83")
			machine.install(filepath.Join(machine.home, "Applications"), "7.83")
			for _, folder := range folders(machine) {
				writeRecentsConfig(t, folder, config)
			}
			machine.wantNoRecents(name)
		})
	}

	// Anything of that name counts: a link, even to nothing, a folder, and a
	// file beside no bundle at all.
	for name, place := range map[string]func(t *testing.T, path string){
		"dangling link": func(t *testing.T, path string) {
			if err := os.Symlink(filepath.Join(t.TempDir(), "missing.ini"), path); err != nil {
				t.Fatal(err)
			}
		},
		"folder": func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		},
		"file": func(t *testing.T, path string) { writeRecentsConfig(t, filepath.Dir(path), config) },
	} {
		t.Run("system "+name, func(t *testing.T) {
			machine := newProfileMachine(t)
			machine.install(filepath.Join(machine.home, "Applications"), "7.83")
			writeRecentsConfig(t, machine.userResource(), config)
			machine.wantRecents(config)
			place(t, filepath.Join(machine.system, recentsConfigName))
			machine.wantNoRecents(name + " beside the system Applications")
		})
	}
}

func TestReadRecentsConfigFollowsNoLink(t *testing.T) {
	config := recentsConfig("1", recentsA)
	outside := t.TempDir()
	target := writeRecentsConfig(t, outside, config)

	t.Run("the file", func(t *testing.T) {
		machine := newProfileMachine(t)
		machine.install(machine.system, "7.83")
		if err := os.MkdirAll(machine.userResource(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(machine.userResource(), recentsConfigName)); err != nil {
			t.Fatal(err)
		}
		machine.wantNoRecents("linked configuration")
	})
	t.Run("a link inside the folder", func(t *testing.T) {
		machine := newProfileMachine(t)
		machine.install(machine.system, "7.83")
		if err := os.Rename(writeRecentsConfig(t, machine.userResource(), config), filepath.Join(machine.userResource(), "real.ini")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("real.ini", filepath.Join(machine.userResource(), recentsConfigName)); err != nil {
			t.Fatal(err)
		}
		machine.wantNoRecents("configuration linked inside its own folder")
	})
	for _, element := range []string{"Library", "Library/Application Support", "Library/Application Support/REAPER", "Applications"} {
		t.Run(element, func(t *testing.T) {
			machine := newProfileMachine(t)
			machine.install(machine.system, "7.83")
			writeRecentsConfig(t, machine.userResource(), config)
			machine.wantRecents(config)
			path := filepath.Join(machine.home, element)
			moved := filepath.Join(t.TempDir(), "moved")
			if err := os.Rename(path, moved); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			} else if os.IsNotExist(err) {
				moved = outside
			}
			if err := os.Symlink(moved, path); err != nil {
				t.Fatal(err)
			}
			machine.wantNoRecents(element + " is a link")
		})
	}
	t.Run("the bundle", func(t *testing.T) {
		machine := newProfileMachine(t)
		writeRecentsConfig(t, machine.userResource(), config)
		bundle := machine.install(t.TempDir(), "7.83")
		if err := os.Symlink(bundle, filepath.Join(machine.system, reaperBundleName)); err != nil {
			t.Fatal(err)
		}
		machine.wantNoRecents("linked bundle")
	})
}

func TestReadRecentsConfigReadsOnlyABoundedRegularFile(t *testing.T) {
	machine := newProfileMachine(t)
	machine.install(machine.system, "7.83")
	exact := recentsConfig("0") + "[x]\ny="
	exact += strings.Repeat("z", maxRecentsConfigBytes-len(exact))
	path := writeRecentsConfig(t, machine.userResource(), exact)
	machine.wantRecents(exact)
	writeRecentsConfig(t, machine.userResource(), exact+"z")
	machine.wantNoRecents("one byte over the bound")

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	machine.wantNoRecents("a folder")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// A FIFO must not hold the call.
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		machine.recents()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a FIFO held the call")
	}
	machine.wantNoRecents("a FIFO")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	if os.Geteuid() != 0 {
		writeRecentsConfig(t, machine.userResource(), recentsConfig("0"))
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		machine.wantNoRecents("no permission on the file")
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(machine.userResource(), 0); err != nil {
			t.Fatal(err)
		}
		machine.wantNoRecents("no permission on the folder")
		if err := os.Chmod(machine.userResource(), 0o700); err != nil { // #nosec G302 -- restoring a temporary folder
			t.Fatal(err)
		}
		machine.wantRecents(recentsConfig("0"))
	}
}

// REAPER replaces the file by renaming a new one into place. A read that spans
// any change is not an answer.
func TestReadRecentsConfigRefusesAFileThatChangesDuringTheRead(t *testing.T) {
	config := recentsConfig("1", recentsA)
	for name, change := range map[string]func(t *testing.T, m *profileMachine, path string){
		"replaced by rename": func(t *testing.T, m *profileMachine, path string) {
			next := path + ".new"
			if err := os.WriteFile(next, []byte(config), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(next, path); err != nil {
				t.Fatal(err)
			}
		},
		"rewritten in place": func(t *testing.T, m *profileMachine, path string) {
			if err := os.WriteFile(path, []byte(recentsConfig("1", recentsB)), 0o600); err != nil {
				t.Fatal(err)
			}
			later := time.Now().Add(2 * time.Second)
			if err := os.Chtimes(path, later, later); err != nil {
				t.Fatal(err)
			}
		},
		"grown": func(t *testing.T, m *profileMachine, path string) {
			if err := os.WriteFile(path, []byte(config+"[x]\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"removed": func(t *testing.T, m *profileMachine, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		},
		"replaced by a link to itself": func(t *testing.T, m *profileMachine, path string) {
			if err := os.Rename(path, path+".real"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(path+".real", path); err != nil {
				t.Fatal(err)
			}
		},
		"joined by a portable one": func(t *testing.T, m *profileMachine, path string) { writeRecentsConfig(t, m.system, config) },
		"uninstalled": func(t *testing.T, m *profileMachine, path string) {
			if err := os.Rename(filepath.Join(m.system, reaperBundleName), filepath.Join(t.TempDir(), "gone")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			machine := newProfileMachine(t)
			machine.install(machine.system, "7.83")
			path := writeRecentsConfig(t, machine.userResource(), config)
			data, ok := machine.probe.readRecentsConfig(context.Background(), func() { change(t, machine, path) })
			if ok || data != nil {
				t.Fatalf("read %q", data)
			}
		})
	}
	machine := newProfileMachine(t)
	machine.install(machine.system, "7.83")
	writeRecentsConfig(t, machine.userResource(), config)
	cancelled, cancel := context.WithCancel(context.Background())
	if data, ok := machine.probe.readRecentsConfig(cancelled, cancel); ok || data != nil {
		t.Fatalf("cancelled read returned %q", data)
	}
	if data, ok := (*platformProbe)(nil).ReadRecentsConfig(context.Background()); ok || data != nil {
		t.Fatalf("no probe read %q", data)
	}
}

// Nothing a recorded path names is looked at: a recorded project that is a
// FIFO, missing, or unreadable changes neither the answer nor the time.
func TestProjectRecentsNeverTouchesARecordedPath(t *testing.T) {
	machine := newProfileMachine(t)
	machine.install(machine.system, "7.83")
	folder := t.TempDir()
	fifo, missing, locked := filepath.Join(folder, "fifo.rpp"), filepath.Join(folder, "missing.rpp"), filepath.Join(folder, "locked.rpp")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(locked, []byte("x"), 0); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	if err := os.Chtimes(locked, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	config := writeRecentsConfig(t, machine.userResource(), recentsConfig("3", fifo, missing, locked))
	before, err := os.ReadDir(machine.userResource())
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(&Manager{}, ProbeSet{Recents: machine.probe}, nil)
	arguments := recentsArguments(t, recentsCall(t, recentsTestNonce, recentsKey(t, fifo), recentsKey(t, missing), recentsKey(t, locked)))
	result, err := service.ProjectRecents(context.Background(), arguments)
	if err != nil || !result.Complete || !slices.Equal(result.Indices, []int{2, 1, 0}) {
		t.Fatalf("result = %+v, %v", result, err)
	}
	info, err := os.Stat(locked)
	if err != nil || !info.ModTime().Equal(stamp) || info.Sys().(*syscall.Stat_t).Atimespec.Sec != stamp.Unix() {
		t.Fatalf("a recorded project was touched: %+v, %v", info, err)
	}
	// And nothing was written beside the configuration.
	after, err := os.ReadDir(machine.userResource())
	if err != nil || len(after) != len(before) {
		t.Fatalf("entries beside %s: %d, then %d, %v", config, len(before), len(after), err)
	}
}
