//go:build !linux

package capture

import "context"

func runPlatform(context.Context, string, uint32, func(Packet), func(uint64), func(string)) error {
	return ErrUnsupportedOS
}
