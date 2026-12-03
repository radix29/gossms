package fabricdw

import (
	"context"
	"time"

	"github.com/radix29/tuikit/widgets"
)

func (f *State) BeginLoad(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	done, started := ctx.Done(), time.Now()
	f.host.Post(func() {
		if ctx.Err() != nil || !f.host.Hosted() {
			return
		}
		if f.stopLoading != nil {
			f.stopLoading()
		}
		f.Loading, f.LoadingAt, f.stopLoading = done, started, cancel
		f.loadingContext = ctx
		f.syncAnimation()
	})
	return func() {
		cancel()
		f.host.Post(func() {
			if f.Loading == done {
				f.Loading, f.stopLoading = nil, nil
				f.loadingContext = nil
				f.syncAnimation()
			}
		})
	}
}

func (f *State) syncAnimation() {
	if f.stopAnimation != nil {
		f.stopAnimation()
		f.stopAnimation = nil
	}
	if !f.active || f.loadingContext == nil || f.loadingContext.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(f.loadingContext)
	f.stopAnimation = cancel
	f.host.Animate("loading Fabric activity", widgets.SpinnerDots3.Interval(), ctx.Done())
}
