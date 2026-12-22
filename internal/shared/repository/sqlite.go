package repository

import (
	"log"
	"os"
	"sync"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	_ "modernc.org/sqlite"
)

var db *gorm.DB

// GORM Models

type User struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Username  string    `gorm:"uniqueIndex;not null" json:"username"`
	Password  string    `gorm:"not null" json:"password"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Application struct {
	ID           uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Path         string    `gorm:"uniqueIndex;not null" json:"path"`
	Domain       string    `gorm:"not null" json:"domain"`
	Provider     string    `gorm:"not null" json:"provider"`
	Title        string    `json:"title"`
	DisplayName  string    `json:"display_name"`
	Version      string    `json:"version"`
	Database     string    `json:"database"`
	DeployMethod string    `json:"deploy_method"`
	Status       string    `gorm:"default:installed" json:"status"`
	Variables    string    `json:"variables"`
	Language     string    `json:"language"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type ContainerApp struct {
	ID            uint        `gorm:"primaryKey;autoIncrement" json:"id"`
	ApplicationID uint        `gorm:"uniqueIndex;not null" json:"application_id"`
	Application   Application `gorm:"foreignKey:ApplicationID;constraint:OnDelete:CASCADE" json:"application"`
	ComposeFile   string      `json:"compose_file"`   // Substituted docker-compose.yml written to disk
	Template      string      `json:"-"`              // The app template (YAML) of the install or last update, unsubstituted; empty for older apps
	HostPort      int         `json:"host_port"`      // Allocated port on host
	ContainerName string      `json:"container_name"` // Main service name/container slug
	ProjectName   string      `json:"project_name"`   // Compose project; empty means compose derives it from the folder
	GitRepo       string      `json:"git_repo"`
	GitBranch     string      `json:"git_branch"`
	SettingsSaved bool        `gorm:"default:false" json:"-"` // False for old records, whose settings are partly only in .env
	CreatedAt     time.Time   `json:"created_at"`
	UpdatedAt     time.Time   `json:"updated_at"`
}

type Config struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Key       string    `gorm:"uniqueIndex;not null" json:"key"`
	Value     string    `gorm:"not null" json:"value"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type WebServer struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Type      string    `gorm:"uniqueIndex;not null" json:"type"`
	Name      string    `gorm:"not null" json:"name"`
	Version   string    `gorm:"not null" json:"version"`
	Active    bool      `gorm:"default:true" json:"active"`
	Status    string    `gorm:"not null" json:"status"`
	Port      int       `json:"port"`
	SSLPort   int       `json:"ssl_port"`
	ConfigDir string    `json:"config_dir"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type WebConfig struct {
	ID              uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Domain          string    `gorm:"uniqueIndex;not null" json:"domain"`
	RootPath        string    `gorm:"not null" json:"root_path"`
	ReverseProxyURL string    `json:"reverse_proxy_url"`
	EnableGzip      bool      `gorm:"default:true" json:"enable_gzip"`
	EnableCache     bool      `gorm:"default:true" json:"enable_cache"`
	WebServer       string    `json:"webserver"`
	SSL             bool      `gorm:"default:false" json:"ssl"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// Backup is a snapshot of an app. It outlives the app, so the app's name is stored with it.
type Backup struct {
	ID            uint   `gorm:"primaryKey;autoIncrement"`
	ApplicationID uint   `gorm:"index;not null"`
	AppName       string // as it was at the time
	Trigger       string // manual, scheduled or before-restore
	StopApp       bool   // stop the app while its files are copied
	Status        string // queued, running, completed, failed or deleting
	Error         string
	Warnings      string // JSON list
	Contents      string // JSON list of what it holds, in words
	Size          int64  // bytes of all files
	Added         int64  // bytes that were stored for it
	CreatedAt     time.Time
	FinishedAt    *time.Time

	LocalSnapshot string // restic snapshot on this server, if any

	RemoteSnapshot string // restic snapshot on S3, if any
	RemoteURL      string // the repository it is in; the settings may name another one by now
	RemoteStatus   string // "", pending, uploading, completed or failed
	RemoteError    string

	RestoreStatus string // "", queued, running, completed or failed
	RestoreError  string
	RestoredAt    *time.Time
}

// TableName keeps app backups apart from the "backups" table of native installations, which has
// other columns and still exists in databases that were upgraded.
func (Backup) TableName() string { return "app_backups" }

// BackupSchedule makes backups of an app regularly and deletes old ones. It affects only backups that
// it made itself.
type BackupSchedule struct {
	ID            uint `gorm:"primaryKey;autoIncrement"`
	ApplicationID uint `gorm:"uniqueIndex;not null"`
	Enabled       bool
	Cron          string    // five fields, in the server's time zone
	StopApp       bool      // stop the app while its files are copied
	KeepLocal     Retention `gorm:"embedded;embeddedPrefix:local_"`
	KeepRemote    Retention `gorm:"embedded;embeddedPrefix:remote_"`
	NextRunAt     *time.Time
	LastRunAt     *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Retention says how many backups to keep: the newest ones, and the newest of as many days, weeks
// and months.
type Retention struct {
	Last    int `json:"last"`
	Daily   int `json:"daily"`
	Weekly  int `json:"weekly"`
	Monthly int `json:"monthly"`
}

// ensureDBDirectory ensures the database directory exists
func ensureDBDirectory() error {
	// Create data directory if it doesn't exist
	if err := os.MkdirAll(globals.DATA_DIR, 0755); err != nil {
		return errs.Wrapf(err, "Failed to create the data directory %s", globals.DATA_DIR)
	}
	// The database holds secrets. Only the panel, which runs as root, needs to read it.
	// Development data may be on a Windows drive, which has no such modes.
	if err := os.Chmod(globals.DATA_DIR, 0700); err != nil && !globals.IsDevelopment() {
		return errs.Wrapf(err, "Failed to protect the data directory %s", globals.DATA_DIR)
	}
	return nil
}

// initDB initializes the GORM database connection and auto-migrates tables
func initDB() error {
	var err error

	// Ensure database directory exists
	if err := ensureDBDirectory(); err != nil {
		return err
	}

	logLevel := logger.Warn
	if globals.IsDevelopment() {
		logLevel = logger.Info
	}

	// Configure GORM logger
	gormLogger := logger.New(
		log.New(log.Writer(), "\r\n", log.LstdFlags),
		logger.Config{
			SlowThreshold:             time.Second,
			LogLevel:                  logLevel,
			IgnoreRecordNotFoundError: true,
			Colorful:                  true,
		},
	)

	// Connect to SQLite database with GORM using pure Go driver (modernc.org/sqlite)
	db, err = gorm.Open(sqlite.Dialector{
		DSN:        globals.DB_PATH + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-4000)&_pragma=temp_store(memory)&_pragma=busy_timeout(5000)",
		DriverName: "sqlite",
	}, &gorm.Config{
		Logger: gormLogger,
	})
	if err != nil {
		return errs.Wrapf(err, "Failed to open the database %s", globals.DB_PATH)
	}

	// Configure GORM database connection pooling limits
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxIdleConns(2)
		sqlDB.SetMaxOpenConns(5)
		sqlDB.SetConnMaxLifetime(time.Hour)
	}

	// Auto-migrate all models
	err = db.AutoMigrate(
		&User{},
		&Application{},
		&WebServer{},
		&WebConfig{},
		&Config{},
		&ContainerApp{},
		&Backup{},
		&BackupSchedule{},
	)
	if err != nil {
		return errs.Wrap(err, "Failed to migrate the database")
	}

	return nil
}

var dbMutex sync.Mutex

// GetDB returns the GORM database instance
func GetDB() *gorm.DB {
	dbMutex.Lock()
	defer dbMutex.Unlock()
	if db == nil {
		if err := initDB(); err != nil {
			panic("Failed to initialize database: " + err.Error())
		}
	}
	return db
}

// Close closes the database connection
func Close() error {
	dbMutex.Lock()
	defer dbMutex.Unlock()
	if db != nil {
		sqlDB, err := db.DB()
		if err != nil {
			return errs.Wrap(err, "Failed to get the database connection")
		}
		db = nil
		return errs.Wrap(sqlDB.Close(), "Failed to close the database")
	}
	return nil
}

// InitDatabase initializes the database
func InitDatabase() error {
	dbMutex.Lock()
	defer dbMutex.Unlock()
	if db == nil {
		if err := initDB(); err != nil {
			return err
		}
	}
	return nil
}

// AgentTokensSinceKey holds the Unix time from which orchestrator tokens are accepted.
const AgentTokensSinceKey = "agent_tokens_since"

// SetConfig creates or replaces one setting. Save alone only inserts, and Key is unique.
func SetConfig(db *gorm.DB, key, value string) error {
	return db.Where("key = ?", key).Assign(Config{Value: value}).FirstOrCreate(&Config{Key: key}).Error
}
