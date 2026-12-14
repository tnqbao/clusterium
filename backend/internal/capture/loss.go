package capture

// dropCounterDelta returns the observed increment, including a new counter's
// observed value following a reset. Loss between polls across a reset is unknown.
func dropCounterDelta(previous, current uint64) uint64 {
	if current < previous {
		return current
	}
	return current - previous
}
