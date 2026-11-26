package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/NONERUN/zapman/internal/spec"
	"github.com/NONERUN/zapman/internal/tools/logips"
)

// gameUpdater is the list updater of a game module, with the data of the
// last run.
type gameUpdater struct {
	// file is the stamp of the game file. When it changes, RunUpdater
	// reads the catalog again.
	file logips.Stamp
	cat  *spec.Catalog
	game *spec.Game
	u    *logips.Updater
	// log is the stamp of the log file at the last read.
	log logips.Stamp
}

// RunUpdater implements backend.Backend.
func (b *Backend) RunUpdater(_ context.Context, id string) ([]string, error) {
	b.upd.Lock()
	defer b.upd.Unlock()
	g, err := b.gameUpdater(id)
	if err != nil {
		return nil, err
	}
	log, err := g.u.Find(b.findExe)
	if err != nil || log == "" {
		return nil, err
	}
	st, err := logips.StampOf(log)
	if err != nil {
		return nil, err
	}
	if st == g.log {
		return nil, nil
	}
	addrs, err := g.u.Addrs(log)
	if err != nil {
		return nil, err
	}
	var added []string
	if len(addrs) > 0 {
		user, stock := g.game.UpdaterLists()
		path, err := b.l.UserFile(user)
		if err != nil {
			return nil, err
		}
		if err := b.ensureGameLists(g, path); err != nil {
			return nil, err
		}
		others := make([]string, 0, len(stock))
		for _, s := range stock {
			others = append(others, filepath.Join(b.l.Lists, s))
		}
		added, err = logips.Merge(path, addrs, others...)
		if err != nil {
			return nil, err
		}
	}
	// After an error the stamp stays: the next call reads the log again.
	g.log = st
	return added, nil
}

// gameUpdater gives the updater of the game id. It reads the catalog only
// when the game file changed. The caller holds b.upd.
func (b *Backend) gameUpdater(id string) (*gameUpdater, error) {
	st, err := logips.StampOf(filepath.Join(b.l.Strategies, spec.GamesDir, id+".json"))
	if err != nil {
		return nil, err
	}
	if g := b.updaters[id]; g != nil && g.file == st {
		return g, nil
	}
	cat, err := b.l.LoadCatalog()
	if err != nil {
		return nil, err
	}
	game := cat.Game(id)
	if game == nil {
		return nil, fmt.Errorf("unknown game %q", id)
	}
	if game.Updater == nil {
		return nil, fmt.Errorf("game %q has no updater", id)
	}
	u, err := logips.New(game.Updater)
	if err != nil {
		return nil, fmt.Errorf("game %q: %w", id, err)
	}
	g := &gameUpdater{file: st, cat: cat, game: game, u: u}
	if b.updaters == nil {
		b.updaters = map[string]*gameUpdater{}
	}
	b.updaters[id] = g
	return g, nil
}

// ensureGameLists makes the user lists of the game when the file at path
// is missing. A new list has the comment and the address of
// EnsureUserFiles.
func (b *Backend) ensureGameLists(g *gameUpdater, path string) error {
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := b.l.EnsureUserFiles(g.cat, []*spec.Game{g.game}); err != nil {
		return fmt.Errorf("make the user files: %w", err)
	}
	return nil
}
