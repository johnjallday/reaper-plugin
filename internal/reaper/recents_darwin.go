//go:build darwin

package reaper

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"syscall"
)

const recentsConfigName = "reaper.ini"

// ReadRecentsConfig reads the one configuration of the installation the
// profile read reports: beside a real application bundle when a reaper.ini
// there makes it portable, otherwise the per-user one. When more than one
// configuration exists at the fixed locations it is not known which one the
// person uses, and none is read. Every folder is opened one element at a time
// and must be a real directory; no link is followed, and no request, workspace
// or manifest value can add a location. The file must be the same regular,
// unchanged file before, during and after the read.
func (p *platformProbe) ReadRecentsConfig(ctx context.Context) ([]byte, bool) {
	return p.readRecentsConfig(ctx, nil)
}

// readRecentsConfig runs during, when set, between the read and the recheck,
// so a test can change the configuration at the moment that matters.
func (p *platformProbe) readRecentsConfig(ctx context.Context, during func()) ([]byte, bool) {
	if p == nil {
		return nil, false
	}
	dir, before, ok := p.locateRecentsConfig()
	if !ok {
		return nil, false
	}
	defer closeRoot(dir)
	// O_NONBLOCK: a FIFO put in place after the look cannot hold the call.
	file, err := dir.OpenFile(recentsConfigName, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !sameUnchangedFile(before, opened) {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(file, maxRecentsConfigBytes+1))
	if err != nil || int64(len(data)) != before.Size() {
		return nil, false
	}
	if during != nil {
		during()
	}
	read, err := file.Stat()
	if err != nil || !sameUnchangedFile(before, read) || ctx.Err() != nil {
		return nil, false
	}
	again, after, ok := p.locateRecentsConfig()
	if !ok {
		return nil, false
	}
	closeRoot(again)
	if !sameUnchangedFile(before, after) {
		return nil, false
	}
	return data, true
}

func sameUnchangedFile(before, after fs.FileInfo) bool {
	return after.Mode().IsRegular() && os.SameFile(before, after) && before.Size() == after.Size() && before.ModTime().Equal(after.ModTime())
}

// locateRecentsConfig returns the folder that holds the one configuration and
// the file as it was seen there. The caller closes the folder.
func (p *platformProbe) locateRecentsConfig() (*os.Root, fs.FileInfo, bool) {
	home := p.openHome()
	defer closeRoot(home)
	system := p.openSystemApplications()
	if home == nil || system == nil {
		closeRoot(system)
		return nil, nil, false
	}
	user, ok := openRecentsFolder(home, "Applications")
	if !ok {
		closeRoot(system)
		return nil, nil, false
	}
	perUser, ok := openRecentsFolder(home, "Library", "Application Support", "REAPER")
	if !ok {
		closeRoot(system)
		closeRoot(user)
		return nil, nil, false
	}

	// What the profile read would use: the first Applications folder with a
	// real bundle, portable when a configuration sits beside that bundle.
	wanted := perUser
	installed := false
	for _, applications := range []*os.Root{system, user} {
		if !installed && hasRealBundle(applications) {
			installed = true
			if regularFileIn(applications, recentsConfigName) {
				wanted = applications
			}
		}
	}

	// Anything named like a configuration counts as one, a link included.
	var found *os.Root
	var info fs.FileInfo
	existing, readable := 0, true
	for _, folder := range []*os.Root{system, user, perUser} {
		if folder == nil {
			continue
		}
		seen, err := folder.Lstat(recentsConfigName)
		switch {
		case err == nil:
			existing++
			found, info = folder, seen
		case !errors.Is(err, fs.ErrNotExist):
			readable = false
		}
	}
	usable := installed && readable && existing == 1 && found == wanted && info.Mode().IsRegular() && info.Size() <= maxRecentsConfigBytes
	for _, folder := range []*os.Root{system, user, perUser} {
		if !usable || folder != found {
			closeRoot(folder)
		}
	}
	if !usable {
		return nil, nil, false
	}
	return found, info, true
}

func hasRealBundle(applications *os.Root) bool {
	bundle, _, ok := openRealDir(applications, reaperBundleName)
	closeRoot(bundle)
	return ok
}

// openRecentsFolder opens elements below parent one at a time, each a real
// directory. A folder that is not there is nil and ok; one that is a link, is
// not a directory or cannot be opened is not ok, because what it holds is not
// known.
func openRecentsFolder(parent *os.Root, elements ...string) (*os.Root, bool) {
	current, owned := parent, false
	for _, element := range elements {
		_, err := current.Lstat(element)
		if err != nil {
			if owned {
				closeRoot(current)
			}
			return nil, errors.Is(err, fs.ErrNotExist)
		}
		next, _, ok := openRealDir(current, element)
		if owned {
			closeRoot(current)
		}
		if !ok {
			return nil, false
		}
		current, owned = next, true
	}
	return current, true
}
