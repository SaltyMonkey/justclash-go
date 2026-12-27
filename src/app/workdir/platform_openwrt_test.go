package workdir

import (
	"crypto/sha256"
	"fmt"
	"os"
	"testing"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
)

func TestOpenWrtFingerprintCompatibility(t *testing.T) {
	digest := func(path string) (string, error) {
		if path == "missing" {
			return "", os.ErrNotExist
		}
		return "digest", nil
	}
	got, err := ConfigFingerprintWithDigest("settings", "controller", digest, "present", "missing")
	if err != nil {
		t.Fatal(err)
	}
	legacy := fmt.Sprintf("generator=%s|uci=settings|controller=controller|tproxy-mark=%d|core-mark=%d|file-present=present:digest|file-missing=missing",
		constants.Version, defaults.NFTableFwmarkFinal, defaults.NFTableFwmarkProxy)
	want := fmt.Sprintf("%x", sha256.Sum256([]byte(legacy)))
	if got != want {
		t.Fatal("fingerprint changed for unchanged OpenWrt inputs")
	}
}
