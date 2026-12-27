package uri

import (
	"errors"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
)

// parseSSH parses an ssh:// URI into a Mihomo SSH outbound struct.
func parseSSH(body string, opts Options) (*SSHProxy, error) {
	raw, query := splitQuery(body)
	authority, _, _ := strings.Cut(raw, "/")

	var userinfo string
	hostport := authority
	if idx := strings.LastIndexByte(authority, '@'); idx >= 0 {
		userinfo = authority[:idx]
		hostport = authority[idx+1:]
	}

	// Ignore SSH URI connection parameters following the user name.
	userinfo, _, _ = strings.Cut(userinfo, ";")

	var username, password string
	var err error
	if user, pass, hasPass := strings.Cut(userinfo, ":"); hasPass {
		username, err = percentDecode(user)
		if err != nil {
			return nil, err
		}
		password, err = percentDecode(pass)
		if err != nil {
			return nil, err
		}
	} else {
		username, err = percentDecode(userinfo)
		if err != nil {
			return nil, err
		}
	}

	server, rawPort, err := parseHostPort(hostport)
	if err != nil {
		return nil, err
	}

	var privateKey, privateKeyPassphrase string
	var hostKeys, hostKeyAlgos []string
	for _, p := range parseQueryParams(query) {
		switch p.key {
		case "username", "user":
			username = queryDecode(p.value)
		case "password", "pass":
			password, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		case "port":
			rawPort = queryDecode(p.value)
		case "private-key", "private_key", "privateKey":
			privateKey, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		case "private-key-passphrase", "private_key_passphrase", "privateKeyPassphrase":
			privateKeyPassphrase, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		case "host-key", "host_key", "hostKey":
			hostKeys = append(hostKeys, splitCSV(queryDecode(p.value))...)
		case "host-key-algorithms", "host_key_algorithms", "hostKeyAlgorithms":
			hostKeyAlgos = append(hostKeyAlgos, splitCSV(queryDecode(p.value))...)
		}
	}

	port, err := normalizePort(rawPort, defaults.SSHPort)
	if err != nil {
		return nil, err
	}
	if server == "" || username == "" {
		return nil, errors.New("missing server or username")
	}

	return &SSHProxy{
		BaseProxy:            newBaseProxy("ssh", server, port, false, opts),
		Username:             username,
		Password:             password,
		PrivateKey:           privateKey,
		PrivateKeyPassphrase: privateKeyPassphrase,
		HostKey:              hostKeys,
		HostKeyAlgorithms:    hostKeyAlgos,
	}, nil
}
