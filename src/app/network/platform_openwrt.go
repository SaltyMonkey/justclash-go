package network

import (
	openwrt "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt"
	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

type SpecInput = openwrt.SpecInput
type Spec = openwrt.Spec
type ApplyError = openwrt.ApplyError

func New(log *logging.Logger) Manager {
	return openwrt.New(log)
}

func BuildSpec(input SpecInput) (Spec, workdir.LayerHashes, error) {
	return openwrt.BuildSpec(input)
}
