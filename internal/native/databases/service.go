package databases

import (
	"github.com/riyaz7us/deployberry/internal/native/models"
	"github.com/riyaz7us/deployberry/internal/native/databases/common"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

func CheckOneService(db string) (common.DBVersion, error) {
	dbConn := repository.GetDB()
	var databaseServer models.DatabaseServer
	err := dbConn.Where("type = ?", db).First(&databaseServer).Error
	if err != nil {
		return common.DBVersion{}, err
	}

	return common.DBVersion{
		Version:      databaseServer.Version,
		Active:       databaseServer.Active,
		RootPassword: databaseServer.RootPassword,
		Port:         databaseServer.Port,
	}, nil
}
