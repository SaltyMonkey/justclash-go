package uri

import (
	"errors"
	"strings"
)

// parseMieru parses a mierus:// URI into a Mihomo mieru outbound struct.
func parseMieru(body string, opts Options) (*MieruProxy, error) {
	raw, query := splitQuery(body)

	var auth string
	hostport := raw
	if idx := strings.LastIndexByte(raw, '@'); idx >= 0 {
		auth = raw[:idx]
		hostport = raw[idx+1:]
	}

	server, authPort, err := parseHostPort(hostport)
	if err != nil {
		return nil, err
	}

	var username, password string
	if auth != "" {
		if user, pass, hasPass := strings.Cut(auth, ":"); hasPass {
			username, err = percentDecode(user)
			if err != nil {
				return nil, err
			}
			password, err = percentDecode(pass)
			if err != nil {
				return nil, err
			}
		} else {
			username, err = percentDecode(auth)
			if err != nil {
				return nil, err
			}
		}
	}

	var multiplexing, transport, handshakeMode, trafficPattern string
	var ports, protocols int
	portVal := authPort
	for _, p := range parseQueryParams(query) {
		switch p.key {
		case "multiplexing":
			multiplexing = queryDecode(p.value)
		case "handshake-mode":
			handshakeMode = queryDecode(p.value)
		case "traffic-pattern":
			trafficPattern = queryDecode(p.value)
		case "port":
			ports++
			if ports == 1 {
				portVal = queryDecode(p.value)
			}
		case "protocol":
			protocols++
			if protocols == 1 {
				transport = strings.ToUpper(queryDecode(p.value))
			}
		}
	}

	if portVal == "" {
		return nil, errors.New("missing server, port or port range")
	}
	if ports == 0 {
		ports = 1 // The authority supplied the port.
	}
	if ports != protocols {
		return nil, errors.New("port and protocol counts must match")
	}
	if transport != "TCP" && transport != "UDP" {
		return nil, errors.New("protocol must be TCP or UDP")
	}
	var port int
	var portRange string
	if start, end, isRange := strings.Cut(portVal, "-"); isRange {
		// Mihomo handles the entire range on one outbound.
		lo, errLo := normalizePort(start, 0)
		hi, errHi := normalizePort(end, 0)
		if errLo != nil || errHi != nil || lo > hi {
			return nil, errors.New("invalid port range")
		}
		portRange = portVal
	} else {
		port, err = normalizePort(portVal, 0)
		if err != nil {
			return nil, err
		}
	}
	if ports > 1 && opts.Warn != nil {
		opts.Warn("mierus: multiple port/protocol pairs, using only the first pair")
	}
	return &MieruProxy{
		BaseProxy:      newBaseProxy("mieru", server, port, true, opts),
		HandshakeMode:  handshakeMode,
		Transport:      transport,
		Username:       username,
		Password:       password,
		Multiplexing:   multiplexing,
		TrafficPattern: trafficPattern,
		PortRange:      portRange,
	}, nil
}
