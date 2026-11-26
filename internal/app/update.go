package app

import (
	"context"

	"github.com/NONERUN/zapman/internal/gui/backend"
	"github.com/NONERUN/zapman/internal/update"
)

// CleanOldVersion implements backend.Backend with update.Clean over the
// zapman folder and the version of the build.
func (b *Backend) CleanOldVersion(context.Context) (backend.CleanReport, error) {
	r, err := update.Clean(b.l.Root, b.version)
	return backend.CleanReport{Deleted: len(r.Deleted), Kept: r.Kept}, err
}
