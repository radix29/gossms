package activity

import (
	"context"
	"time"

	gosmo "github.com/radix29/gosmo"
)

// Progress is one reading of the running commands that report how far along
// they are, longest running first.
type Progress struct {
	At   time.Time
	Rows []gosmo.RequestProgress
}

func collectProgress(ctx context.Context, src Source) (Progress, error) {
	rows, err := src.RequestProgress(ctx)
	if err != nil {
		return Progress{}, err
	}
	return Progress{At: time.Now(), Rows: rows}, nil
}
