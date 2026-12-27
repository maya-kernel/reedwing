package parts

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/maya-kernel/reedwing/internal/keeper"
	"github.com/maya-kernel/reedwing/internal/releases"
)

const (
	// previousFile is only there while a new version is being tried. It has the version
	// from before, or nothing for the one in the image.
	previousFile     = "previous"
	unfinishedFolder = "unfinished"

	// The programs run as other users, who may read what is here but not change it.
	folderMode = 0o755
	fileMode   = 0o644
)

// shelf is a part's shared folder. Every version added to it has a folder of its own, and
// a file says which one the keeper runs.
type shelf struct {
	folder string
}

// openShelf goes back to the version from before if Reedwing stopped while it was trying a
// new one.
func openShelf(folder string) (shelf, error) {
	opened := shelf{folder: folder}
	if err := os.MkdirAll(folder, folderMode); err != nil {
		return opened, err
	}
	if _, err := os.Stat(opened.path(previousFile)); errors.Is(err, os.ErrNotExist) {
		return opened, nil
	}
	return opened, opened.goBack()
}

// add makes a folder for a version. It only gets its name once it is filled.
func (shelf shelf) add(version string, fill func(folder string) error) error {
	unfinished, finished := shelf.path(unfinishedFolder), shelf.path(version)
	if err := errors.Join(os.RemoveAll(unfinished), os.RemoveAll(finished)); err != nil {
		return err
	}
	defer os.RemoveAll(unfinished)
	if err := os.Mkdir(unfinished, folderMode); err != nil {
		return err
	}
	if err := fill(unfinished); err != nil {
		return err
	}
	return os.Rename(unfinished, finished)
}

// try makes the keeper switch to a version, until goBack or keep is called.
func (shelf shelf) try(version string) error {
	if err := shelf.write(previousFile, shelf.chosen()); err != nil {
		return err
	}
	return shelf.write(keeper.VersionFile, version)
}

func (shelf shelf) goBack() error {
	previous, err := os.ReadFile(shelf.path(previousFile))
	if err != nil {
		return err
	}
	if len(previous) == 0 {
		err = os.RemoveAll(shelf.path(keeper.VersionFile))
	} else {
		err = shelf.write(keeper.VersionFile, string(previous))
	}
	if err != nil {
		return err
	}
	return os.Remove(shelf.path(previousFile))
}

func (shelf shelf) keep() error {
	return os.Remove(shelf.path(previousFile))
}

// tidy deletes the versions that no longer run.
func (shelf shelf) tidy() error {
	entries, err := os.ReadDir(shelf.folder)
	if err != nil {
		return err
	}
	chosen := shelf.chosen()
	var problems error
	for _, entry := range entries {
		if releases.IsNumbered(entry.Name()) && entry.Name() != chosen {
			problems = errors.Join(problems, os.RemoveAll(shelf.path(entry.Name())))
		}
	}
	return problems
}

// chosen is the version the keeper should run, or nothing for the one in the image.
func (shelf shelf) chosen() string {
	content, err := os.ReadFile(shelf.path(keeper.VersionFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(content))
}

// write replaces a file in one step, because the keeper can read it at any time.
func (shelf shelf) write(name, content string) error {
	unfinished := shelf.path(name + ".new")
	if err := os.WriteFile(unfinished, []byte(content), fileMode); err != nil {
		return err
	}
	return os.Rename(unfinished, shelf.path(name))
}

func (shelf shelf) path(name string) string {
	return filepath.Join(shelf.folder, name)
}
