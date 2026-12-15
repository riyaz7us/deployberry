package backups

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/restic"

	"gorm.io/gorm"
)

// Keys in the config table.
const (
	settingsKey = "backup_settings"
	recoveryKey = "backup_recovery_key" // password of the repositories
)

// settings say where backups are stored: on this server, on S3, or on both.
type settings struct {
	Local bool       `json:"local"`
	S3    s3Settings `json:"s3"`
}

type s3Settings struct {
	Enabled   bool   `json:"enabled"`
	Endpoint  string `json:"endpoint"` // https://s3.example.com
	Region    string `json:"region"`
	Bucket    string `json:"bucket"`
	Folder    string `json:"folder"` // of this server in the bucket
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key,omitempty"`
}

var (
	bucketRegex   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]+$`)
	folderRegex   = regexp.MustCompile(`^[a-zA-Z0-9._-]+(/[a-zA-Z0-9._-]+)*$`)
	hostCharRegex = regexp.MustCompile(`[^a-zA-Z0-9-]+`)
)

func readConfig(key string) (string, error) {
	var config repository.Config
	err := repository.GetDB().Where("key = ?", key).First(&config).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	return config.Value, errs.Wrapf(err, "Failed to read the setting %s", key)
}

func writeConfig(key, value string) error {
	var config repository.Config
	db := repository.GetDB()
	if err := db.Where("key = ?", key).Limit(1).Find(&config).Error; err != nil {
		return errs.Wrapf(err, "Failed to read the setting %s", key)
	}
	config.Key, config.Value = key, value
	return errs.Wrapf(db.Save(&config).Error, "Failed to save the setting %s", key)
}

func loadSettings() (settings, error) {
	s := settings{Local: true}
	value, err := readConfig(settingsKey)
	if err != nil || value == "" {
		return s, err
	}
	return s, errs.Wrap(json.Unmarshal([]byte(value), &s), "Failed to decode the backup settings")
}

func (s settings) save() error {
	value, err := json.Marshal(s)
	if err != nil {
		return errs.Wrap(err, "Failed to encode the backup settings")
	}
	return writeConfig(settingsKey, string(value))
}

// normalize cleans up what the user entered and checks it.
func (s *settings) normalize() error {
	if !s.Local && !s.S3.Enabled {
		return errors.New("choose at least one place to store backups")
	}
	if !s.S3.Enabled {
		return nil
	}

	s3 := &s.S3
	s3.Endpoint = normalizeEndpoint(s3.Endpoint)
	u, err := url.Parse(s3.Endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.Path != "" || u.RawQuery != "" || u.User != nil {
		return errors.New("enter the endpoint as an address without a path, such as https://s3.example.com")
	}
	s3.Bucket = strings.TrimSpace(s3.Bucket)
	if !bucketRegex.MatchString(s3.Bucket) {
		return errors.New("invalid bucket name")
	}
	s3.Folder = strings.Trim(strings.TrimSpace(s3.Folder), "/")
	if s3.Folder == "" {
		s3.Folder = defaultFolder()
	}
	if !folderRegex.MatchString(s3.Folder) || strings.Contains(s3.Folder, "..") {
		return errors.New("the folder may contain only letters, digits, dots, dashes and slashes")
	}
	s3.Region = strings.TrimSpace(s3.Region)
	s3.AccessKey = strings.TrimSpace(s3.AccessKey)
	s3.SecretKey = strings.TrimSpace(s3.SecretKey)
	if s3.AccessKey == "" || s3.SecretKey == "" {
		return errors.New("enter the access key and the secret key")
	}
	return nil
}

func normalizeEndpoint(endpoint string) string {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if endpoint != "" && !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	return endpoint
}

// defaultFolder keeps servers that share a bucket apart.
func defaultFolder() string {
	host, _ := os.Hostname()
	host = strings.Trim(hostCharRegex.ReplaceAllString(host, "-"), "-")
	if host == "" {
		host = "server"
	}
	return "deployberry/" + host
}

// password returns the recovery key, which encrypts all repositories. Start creates it.
func password() (string, error) {
	key, err := readConfig(recoveryKey)
	if err == nil && key == "" {
		err = errors.New("the recovery key is missing from the panel's database")
	}
	return key, err
}

func ensurePassword() error {
	key, err := readConfig(recoveryKey)
	if err != nil || key != "" {
		return err
	}
	return writeConfig(recoveryKey, rand.Text())
}

func localRepo() (restic.Repo, error) {
	key, err := password()
	return restic.Repo{URL: filepath.Join(globals.BACKUPS_DIR, "restic"), Password: key}, err
}

// remoteRepo returns the repository on S3. It also works while S3 is turned off, to read or delete
// the backups that are still there.
func (s settings) remoteRepo() (restic.Repo, error) {
	if s.S3.Bucket == "" {
		return restic.Repo{}, errors.New("S3 storage is not set up")
	}
	key, err := password()
	if err != nil {
		return restic.Repo{}, err
	}
	env := []string{"AWS_ACCESS_KEY_ID=" + s.S3.AccessKey, "AWS_SECRET_ACCESS_KEY=" + s.S3.SecretKey}
	if s.S3.Region != "" {
		env = append(env, "AWS_DEFAULT_REGION="+s.S3.Region)
	}
	return restic.Repo{
		URL:      fmt.Sprintf("s3:%s/%s/%s", s.S3.Endpoint, s.S3.Bucket, s.S3.Folder),
		Password: key,
		Env:      env,
	}, nil
}

// connect opens the repository on S3 and creates it if necessary. Restic itself would retry for a long
// time when the storage does not answer, and keep other backups waiting.
func connect(ctx context.Context, remote restic.Repo, like *restic.Repo) error {
	connectCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	err := remote.Ensure(connectCtx, like)
	if err != nil && connectCtx.Err() != nil {
		return errors.New("the S3 storage did not answer within a minute")
	}
	if err != nil {
		return fmt.Errorf("the S3 storage could not be opened: %w", err)
	}
	return nil
}

// prepare returns the repositories that are in use; one that is not is nil. The one on this server
// is created if necessary. The one on S3 is not contacted.
func (s settings) prepare(ctx context.Context) (local, remote *restic.Repo, err error) {
	if s.Local {
		repo, err := localRepo()
		if err != nil {
			return nil, nil, err
		}
		if err := repo.Ensure(ctx, nil); err != nil {
			return nil, nil, fmt.Errorf("failed to open the backup storage on this server: %w", err)
		}
		local = &repo
	}
	if s.S3.Enabled {
		repo, err := s.remoteRepo()
		if err != nil {
			return nil, nil, err
		}
		remote = &repo
	}
	return local, remote, nil
}
