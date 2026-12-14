// Package models holds the database tables only native apps use. Names and columns are those
// of the earlier shared/repository models, so existing panel databases keep their data.
package models

import (
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

type Backup struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Name      string    `gorm:"not null" json:"name"`
	Path      string    `gorm:"not null" json:"path"`
	Type      string    `gorm:"not null" json:"type"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type DatabaseCredential struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Host      string    `gorm:"not null" json:"host"`
	Port      int       `gorm:"not null" json:"port"`
	Database  string    `gorm:"not null" json:"database"`
	Username  string    `gorm:"not null" json:"username"`
	Password  string    `gorm:"not null" json:"password"`
	Type      string    `gorm:"not null" json:"type"`
	AppID     uint      `json:"app_id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Cron struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Name      string    `gorm:"not null" json:"name"`
	Command   string    `gorm:"not null" json:"command"`
	Schedule  string    `gorm:"not null" json:"schedule"`
	Active    bool      `gorm:"default:true" json:"active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Language struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Name      string    `gorm:"not null" json:"name"`
	Version   string    `gorm:"not null" json:"version"`
	Active    bool      `gorm:"default:true" json:"active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type DatabaseServer struct {
	ID           uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Type         string    `gorm:"uniqueIndex;not null" json:"type"`
	Version      string    `gorm:"not null" json:"version"`
	Active       bool      `gorm:"default:true" json:"active"`
	Port         int       `json:"port"`
	RootPassword string    `json:"root_password"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Migrate creates or updates the native tables.
func Migrate() error {
	return repository.GetDB().AutoMigrate(&Backup{}, &DatabaseCredential{}, &Cron{}, &Language{}, &DatabaseServer{})
}
