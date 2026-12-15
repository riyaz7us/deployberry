package repository

import "github.com/riyaz7us/deployberry/internal/shared/errs"

// InDocker reports whether the application runs in Docker. Other applications are left from a
// native installation, or are managed by a release that adds them (see containerapps.OtherApps).
func (a *Application) InDocker() bool {
	return a.Language == "docker"
}

// FindApp returns an application. When there is none, errors.Is(err, gorm.ErrRecordNotFound) holds.
func FindApp(id any) (*Application, error) {
	var app Application
	if err := GetDB().Where("id = ?", id).First(&app).Error; err != nil {
		return nil, errs.Wrap(err, "Failed to load the app")
	}
	return &app, nil
}

// FindAppByPath returns the application in a folder. When there is none,
// errors.Is(err, gorm.ErrRecordNotFound) holds.
func FindAppByPath(path string) (*Application, error) {
	var app Application
	if err := GetDB().Where("path = ?", path).First(&app).Error; err != nil {
		return nil, errs.Wrap(err, "Failed to load the app")
	}
	return &app, nil
}

// FindContainerApp returns the Docker settings of an application. When it has none,
// errors.Is(err, gorm.ErrRecordNotFound) holds.
func FindContainerApp(appID uint) (*ContainerApp, error) {
	var containerApp ContainerApp
	if err := GetDB().Where("application_id = ?", appID).First(&containerApp).Error; err != nil {
		return nil, errs.Wrap(err, "Failed to load the app's container settings")
	}
	return &containerApp, nil
}
