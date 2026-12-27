package resources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	"github.com/SaltyMonkey/justclash-go/src/app/downloads"
	doh "github.com/SaltyMonkey/justclash-go/src/app/resources/doh"
	useragent "github.com/SaltyMonkey/justclash-go/src/app/resources/useragent"
	httpclient "github.com/SaltyMonkey/justclash-go/src/internal/httpclient"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

const (
	dataFileMode = 0o644
	dataDirMode  = 0o755
)

// Target describes a downloadable built-in JSON data file and its validator.
type Target struct {
	Label    string
	Filename string
	DestPath string
	Validate func(string) error
}

// DefaultTargets returns all built-in JSON service data files updated by resources data update.
func DefaultTargets() []Target {
	return []Target{
		{
			Label:    "ruleset list",
			Filename: paths.RulesetsFilename,
			DestPath: paths.RulesetsFile,
			Validate: validateRulesetsJSON,
		},
		{
			Label:    "block ruleset list",
			Filename: paths.RulesetsBlocksFilename,
			DestPath: paths.RulesetsBlocksFile,
			Validate: validateRulesetsJSON,
		},
		{
			Label:    "user agents list",
			Filename: paths.UserAgentsFilename,
			DestPath: paths.UserAgentsFile,
			Validate: useragent.ValidateFile,
		},
		{
			Label:    "DoH resolver list",
			Filename: paths.DoHFilename,
			DestPath: paths.DoHFile,
			Validate: doh.ValidateFile,
		},
	}
}

// UpdateAll reports only files actually replaced by a successful update.
func UpdateAll(ctx context.Context, client *httpclient.Client, baseURL string, targets []Target, onUpdate func(Target)) error {
	update, err := PrepareUpdate(ctx, client, baseURL, targets)
	if err != nil {
		return err
	}
	defer update.Close()
	_, err = update.Commit(ctx, onUpdate)
	return err
}

// PrepareUpdate downloads and validates the whole set before touching installed files.
// The caller must close the update even if it decides not to commit it.
func PrepareUpdate(ctx context.Context, client *httpclient.Client, baseURL string, targets []Target) (*Update, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return nil, errors.New("service data download URL is empty")
	}
	if client == nil {
		client = downloads.NewClient()
		defer client.CloseIdleConnections()
	}
	client = client.WithBodyLimit(policy.MaxDataFileBytes)

	dir, err := os.MkdirTemp("", constants.ProgName+"-data-*")
	if err != nil {
		return nil, fmt.Errorf("stage service data: %w", err)
	}
	update := &Update{dir: dir}
	for i, target := range targets {
		downloadURL := base + "/" + target.Filename
		path := filepath.Join(dir, fmt.Sprint(i))
		_, sum, err := client.DownloadToFileSHA256(ctx, downloadURL, path, dataFileMode, nil, target.Validate)
		if err != nil {
			update.Close()
			return nil, fmt.Errorf("update %s (%s): %w", target.Label, target.Filename, err)
		}
		update.files = append(update.files, stagedFile{Target: target, path: path, sha256: sum})
	}
	return update, nil
}

func validateRulesetsJSON(path string) error {
	items, err := jsonutil.DecodeFile[[]config.RulesetEntry](path)
	if err != nil {
		return err
	}
	if items == nil {
		return errors.New("expected JSON array, got null")
	}
	for i, item := range items {
		if strings.TrimSpace(item.Name) == "" ||
			strings.TrimSpace(item.ID) == "" ||
			strings.TrimSpace(item.Type) == "" ||
			strings.TrimSpace(item.Format) == "" ||
			strings.TrimSpace(item.URL) == "" {
			return fmt.Errorf("entry %d is missing required fields", i)
		}
	}
	return nil
}
