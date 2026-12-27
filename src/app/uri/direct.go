package uri

// parseDirect builds a synthetic Mihomo direct outbound struct.
func parseDirect(opts Options) *DirectProxy {
	return &DirectProxy{
		BaseProxy: newBaseProxy("direct", "", 0, true, opts),
	}
}
