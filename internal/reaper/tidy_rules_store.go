package reaper

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// The session rules are kept once for the studio, in the data folder that Ori
// gives this plugin. Every workspace gets the same folder, from the pop-up and
// from an assistant's survey alike. The type of each project file is in a file of
// its own, so that answering for one song never refuses a save on another.
const (
	// TidyRulesSchemaVersion is the version of both files.
	TidyRulesSchemaVersion = 1

	tidyRulesFileName        = "tidy-rules.json"
	tidyProjectTypesFileName = "tidy-project-types.json"
	maxTidyRulesFileBytes    = 64 << 10
	maxTidyTypesFileBytes    = 1 << 20

	// tidyNoRulesRevision is the revision while no rules file is there.
	tidyNoRulesRevision = "none"
)

var errTidyDataUnreadable = errors.New("tidy data file is unreadable")

type tidyDataStore struct{ root string }

func newTidyDataStore(host HostContext) tidyDataStore {
	return tidyDataStore{root: filepath.Clean(strings.TrimSpace(host.PluginDataRoot))}
}

// read returns nil when the file is not there. Anything else that is not a plain
// file of a fair size is unreadable, and is left as it is.
func (s tidyDataStore) read(name string, maximum int) ([]byte, error) {
	if !filepath.IsAbs(s.root) {
		return nil, errTidyDataUnreadable
	}
	path := filepath.Join(s.root, name)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) { // #nosec G304 -- fixed file in the plugin's own data folder
		return nil, nil
	}
	data, err := readBoundedRegularTidyFile(path, s.root, maximum)
	if err != nil {
		return nil, errTidyDataUnreadable
	}
	return data, nil
}

// write makes the folder on the first save: Ori names it and does not create it.
func (s tidyDataStore) write(name string, value any, maximum int) ([]byte, error) {
	if !filepath.IsAbs(s.root) {
		return nil, errors.New("tidy data folder is unavailable")
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil || len(data)+1 > maximum {
		return nil, errors.New("tidy data file is too large")
	}
	if err := os.MkdirAll(s.root, 0o750); err != nil {
		return nil, errors.New("tidy data folder could not be created")
	}
	info, err := os.Lstat(s.root) // #nosec G304 -- the plugin's own data folder, named by the host
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("tidy data folder is unsafe")
	}
	data = append(data, '\n')
	return data, atomicWriteTidyFile(s.root, filepath.Join(s.root, name), data)
}

// tidyLoadedRules are the rules in force. Unreadable means that a file is there
// and says nothing, so Rules is the standard.
type tidyLoadedRules struct {
	Rules      TidyRuleSet
	Revision   string
	Unreadable bool
}

func (s tidyDataStore) loadRules(standard TidyRuleSet) tidyLoadedRules {
	loaded := tidyLoadedRules{Rules: tidyRulesFile{}.resolve(standard), Revision: tidyNoRulesRevision}
	data, err := s.read(tidyRulesFileName, maxTidyRulesFileBytes)
	if err == nil && data == nil {
		return loaded
	}
	var file tidyRulesFile
	if err != nil || decodeStrictTidyJSON(data, maxTidyRulesFileBytes, &file) != nil || file.validate(standard) != nil {
		loaded.Unreadable = true
		return loaded
	}
	loaded.Rules, loaded.Revision = file.resolve(standard), tidyRulesRevision(data)
	return loaded
}

func (s tidyDataStore) saveRules(rules, standard TidyRuleSet) (tidyLoadedRules, error) {
	file := tidyRulesFileFrom(rules, standard)
	if err := file.validate(standard); err != nil {
		return tidyLoadedRules{}, err
	}
	data, err := s.write(tidyRulesFileName, file, maxTidyRulesFileBytes)
	if err != nil {
		return tidyLoadedRules{}, err
	}
	return tidyLoadedRules{Rules: file.resolve(standard), Revision: tidyRulesRevision(data)}, nil
}

func tidyRulesRevision(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

type tidyProjectTypesFile struct {
	SchemaVersion int               `json:"schema_version"`
	Projects      []tidyProjectType `json:"projects"`
}

// tidyProjectType is the type of one project file, by its path without symbolic
// links. A file that moved, or a copy of one, is a file that nobody answered for.
type tidyProjectType struct {
	Project  string    `json:"project"`
	TypeID   string    `json:"type_id"`
	ChosenAt time.Time `json:"chosen_at"`
}

func (f tidyProjectTypesFile) index(project string) int {
	return slices.IndexFunc(f.Projects, func(entry tidyProjectType) bool {
		if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
			return strings.EqualFold(entry.Project, project)
		}
		return entry.Project == project
	})
}

func (s tidyDataStore) loadProjectTypes() (tidyProjectTypesFile, error) {
	file := tidyProjectTypesFile{SchemaVersion: TidyRulesSchemaVersion, Projects: []tidyProjectType{}}
	data, err := s.read(tidyProjectTypesFileName, maxTidyTypesFileBytes)
	if err != nil || data == nil {
		return file, err
	}
	var stored tidyProjectTypesFile
	if decodeStrictTidyJSON(data, maxTidyTypesFileBytes, &stored) != nil || stored.SchemaVersion != TidyRulesSchemaVersion ||
		slices.ContainsFunc(stored.Projects, func(entry tidyProjectType) bool {
			return !filepath.IsAbs(entry.Project) || invalidRequiredText(entry.Project, maxTidyPathBytes) || !validTidyID(entry.TypeID)
		}) {
		return file, errTidyDataUnreadable
	}
	return stored, nil
}

// projectType returns the type chosen for a project file, or "".
func (s tidyDataStore) projectType(project string) (string, error) {
	file, err := s.loadProjectTypes()
	if err != nil {
		return "", err
	}
	if index := file.index(project); index >= 0 {
		return file.Projects[index].TypeID, nil
	}
	return "", nil
}

func (s tidyDataStore) chooseProjectType(project, typeID string, now time.Time) error {
	file, err := s.loadProjectTypes()
	if err != nil {
		return err
	}
	if index := file.index(project); index >= 0 {
		file.Projects = slices.Delete(file.Projects, index, index+1)
	}
	file.Projects = append(file.Projects, tidyProjectType{Project: project, TypeID: typeID, ChosenAt: now.UTC()})
	// The longest-standing answers go first when the file is full. Tidy asks for
	// those projects again.
	for {
		data, err := json.MarshalIndent(file, "", "  ")
		if err != nil {
			return errors.New("tidy project types are invalid")
		}
		if len(data)+1 <= maxTidyTypesFileBytes || len(file.Projects) == 1 {
			break
		}
		file.Projects = file.Projects[max(1, len(file.Projects)/10):]
	}
	_, err = s.write(tidyProjectTypesFileName, file, maxTidyTypesFileBytes)
	return err
}

// tidyProjectKey names a project file: its path without symbolic links.
func tidyProjectKey(host HostContext) (string, error) {
	if _, err := resolveTidyProjectRoot(host); err != nil {
		return "", err
	}
	path, err := filepath.EvalSymlinks(filepath.Clean(host.ProjectEntry))
	if err != nil || !filepath.IsAbs(path) || invalidRequiredText(path, maxTidyPathBytes) {
		return "", errors.New("tidy project entry is invalid")
	}
	return path, nil
}
