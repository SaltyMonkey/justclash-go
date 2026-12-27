package generator

import (
	"fmt"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

func (st *buildState) buildListeners(cfg *uci.Config, tproxyPort int, ipv6Enabled bool) ([]Listener, []string) {
	listeners := []Listener{
		{
			Name:   "tproxy-v4",
			Type:   "tproxy",
			Port:   tproxyPort,
			Listen: "127.0.0.1",
		},
	}
	if ipv6Enabled {
		listeners = append(listeners, Listener{
			Name:   "tproxy-v6",
			Type:   "tproxy",
			Port:   tproxyPort,
			Listen: "::1",
		})
	}

	var inboundRules []string
	for _, sec := range cfg.SectionsByType("inbound") {
		if !(&sec).GetBoolOr("enabled", true) {
			continue
		}
		name := strings.TrimSpace(sec.GetOr("name", ""))
		inboundType := strings.TrimSpace(sec.GetOr("type", "mixed"))
		port := (&sec).GetIntOr("port", defaults.InboundPort)
		exitRule := strings.TrimSpace(sec.GetOr("exit_rule", defaults.InboundExitRule))
		if name == "" {
			continue
		}

		var users []ListenerUser
		invalid := false
		for _, entry := range sec.GetList("authentication") {
			if entry == "" {
				continue
			}
			user, pass, ok := strings.Cut(entry, ":")
			if !ok || user == "" || pass == "" {
				st.warnf("skip inbound %q: invalid authentication entry", name)
				invalid = true
				break
			}
			users = append(users, ListenerUser{
				Username: user,
				Password: pass,
			})
		}
		if invalid {
			continue
		}
		if len(users) == 0 {
			st.warnf("inbound %q allows connections without authentication", name)
		}

		listeners = append(listeners, Listener{
			Name:   name,
			Type:   inboundType,
			Listen: "0.0.0.0",
			Port:   port,
			UDP:    inboundType != "http",
			Users:  users,
		})

		if exitRule != defaults.InboundExitRule {
			inboundRules = append(inboundRules, fmt.Sprintf("IN-NAME,%s,%s", name, exitRule))
		}
	}

	return listeners, inboundRules
}
