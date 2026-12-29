//go:build darwin || windows || linux

package platform

import (
	"github.com/vivaui/viva/app/singleinstance"
)

// AppID is the bundle identifier shared with Info.plist; a second launch finds
// the running copy through it.
const AppID = "top.yujinping.cdx"

// Claim is this process's right to be the one running copy of the app.
type Claim struct{ inner *singleinstance.Instance }

// Close releases the claim (safe on nil and more than once).
func (c *Claim) Close() {
	if c != nil {
		c.inner.Close()
	}
}

// Acquire claims single-instance. onLaunch runs on a goroutine of its own for
// every later launch (a second open from Finder, a terminal, a Dock click);
// primary is false when another copy already runs — the arguments went to it
// and this process should exit without opening a window. err is non-nil when
// the claim cannot be made either way; the caller may then continue as an
// unclaimed copy.
func Acquire(args []string, onLaunch func(args []string)) (claim *Claim, primary bool, err error) {
	inner, primary, err := singleinstance.SingleInstance(AppID, args, func(l singleinstance.Launch) {
		if onLaunch != nil {
			onLaunch(l.Args)
		}
	})
	if err != nil || !primary {
		return nil, primary, err
	}
	return &Claim{inner: inner}, true, nil
}
