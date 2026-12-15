package shell

import (
	"crypto/rand"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"

	"gorm.io/gorm"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

func StartupCheck() error {
	if err := repository.InitDatabase(); err != nil {
		panic("Failed to initialize database: " + err.Error())
	}
	if err := InitializeDeployBerryEnv(); err != nil {
		errs.Log("Warning: Failed to initialize master DeployBerry environment:", err)
	}
	jwtSecret := GetJWTSecret()
	os.Setenv("JWT_SECRET", jwtSecret)
	return nil
}

func GetJWTSecret() string {
	if envSecret := os.Getenv("JWT_SECRET"); envSecret != "" {
		return envSecret
	}
	db := repository.GetDB()
	var jwtSecret repository.Config
	err := db.Where("key = ?", "jwt_secret").First(&jwtSecret).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			secret := make([]byte, 32)
			if _, err := rand.Read(secret); err != nil {
				panic("Failed to generate JWT secret: " + err.Error())
			}
			secretBase64 := base64.StdEncoding.EncodeToString(secret)
			SetJWTSecret(secretBase64)
			return secretBase64
		}
		panic("Failed to get JWT secret: " + err.Error())
	}
	return jwtSecret.Value
}

func SetJWTSecret(secret string) {
	db := repository.GetDB()
	if err := db.Create(&repository.Config{Key: "jwt_secret", Value: secret}).Error; err != nil {
		panic("Failed to set JWT secret: " + err.Error())
	}
}

func InitializeDeployBerryEnv() error {
	envPath := globals.ENV_PATH

	if globals.IsDevelopment() {
		if _, err := os.Stat(envPath); os.IsNotExist(err) {
			_ = os.MkdirAll(filepath.Dir(envPath), 0755)
			baseEnv := "#!/bin/bash\nexport PATH=\"$PATH\"\n"
			if err := os.WriteFile(envPath, []byte(baseEnv), 0644); err != nil {
				return errs.Wrapf(err, "Failed to create the environment file %s", envPath)
			}
		}
		if err := exec.Command("id", "-u", "panel_apps").Run(); err != nil {
			return errs.Wrap(err, "Required system user 'panel_apps' is missing. Please run 'make dev-setup' first")
		}
		return nil
	}

	if _, err := os.Stat(envPath); os.IsNotExist(err) {
		return errs.Wrapf(err, "Global environment file %s is missing. Please run the installer first", envPath)
	}

	if err := exec.Command("getent", "group", "www-data").Run(); err != nil {
		return errs.Wrap(err, "Required system group 'www-data' is missing. Please run the installer first")
	}

	if err := exec.Command("id", "-u", "panel_apps").Run(); err != nil {
		return errs.Wrap(err, "Required system user 'panel_apps' is missing. Please run the installer first")
	}

	return nil
}
